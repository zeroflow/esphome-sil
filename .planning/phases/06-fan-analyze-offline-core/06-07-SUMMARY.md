---
phase: 06-fan-analyze-offline-core
plan: 07
subsystem: analysis
tags: [go, report, html-template, uplot, golden-file, offline, decimation]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-01 recording/estimate/replay; 06-05 compare.Verify, Tolerance, LoadTolerance; 06-06 fit.Identify and the unobservable provenance; 06-02 pinned Noctua and fan2; ui.FS vendored uPlot"
provides:
  - "internal/analyze/report: Input, Render, RenderWithVerdict, decimate, noLinkText; embedded report.html.tmpl, report.js, report.css"
  - "sil fan-analyze report --fit REC [--holdout REC] [--base FAN] [--tolerance FILE] <fan.toml> --out FILE (ReportCmd); result {out, report_sha256, verdict pass|fail|none, holdout bool|null}; exit 0 whatever the verdict"
  - "plot ids sweep_up, sweep_down, step, startstop and holdout_ variants, element id report-data, table ids metrics, skipped, inputs, parameters, unobservable, basefit, warnings, element id verdict"
  - "fit.PPRWarning (exported wrapper of the D-08 rule), testdata/report-short-plan.toml (44 segments, 171 s), testdata/report.golden.html, the repo's first golden-file helper (-update flag)"
affects: [06-08, 07-fan-analyze-run, 08-hold-out-run]

actuals:
  tokens: 22400
  tasks: 3
  commits: 5
plan_head_before: bd238828071d0d426712dd5a24a55304a1360a2f
plan_head_after: 81beb9c067e6a8275c348354d4c9ee9169330c48
commits: 5

tech-stack:
  added: []
  patterns:
    - "html/template for every file-derived string; JSON data block from json.Marshal (escapes <, >, &) in a type application/json script; report.js uses createElement and textContent only"
    - "inlined vendored script: leading banner stripped by regexp, Render refuses the result if it still holds http or </script; MIT notice emitted as template.HTML (html/template would drop a comment written in the template)"
    - "noLinkText puts U+2060 after the colon of every :// in user-supplied display strings; [sources] texts are never printed; a final guard fails Render if http:// or https:// is in the page"
    - "decimation by index: min/max buckets taken on the measured series, the same indexes applied to every series of a plot so they keep one shared x array"

key-files:
  created:
    - internal/analyze/report/report.go
    - internal/analyze/report/report.html.tmpl
    - internal/analyze/report/report.js
    - internal/analyze/report/report.css
    - internal/analyze/report/report_test.go
    - internal/analyze/report/testdata/report.golden.html
    - internal/analyze/report/testdata/report-short-plan.toml
    - internal/cli/analyze_report.go
    - internal/cli/analyze_report_test.go
    - uitest/report_test.go
  modified:
    - internal/cli/analyze.go
    - internal/analyze/fit/fit.go

key-decisions:
  - "The CLI result field holdout is the verdict's own holdout flag (false for an in-sample verdict), null without --holdout; Render gained a sibling RenderWithVerdict so the verb gets the verdict it rendered instead of computing it twice"
  - "A path that fit wrote as unobservable gets the reason of fit.Identify at the written values; Identify at a stand-in value can say 'not flat' (06-06 deviation 5), so that case says so with the two deltas instead of inventing a reason"
  - "Sweep plots carry measured points, the replay tail rate as the model line and the fan's steady curve at the same duties, all on one x array; step and start/stop plots are 1 s windows every 0.5 s, with a null gap point between non-adjacent spans"
  - "The short golden plan lives in testdata/report-short-plan.toml and is loaded by both the golden test and the browser test, so there is one copy of it"

requirements-completed: [ANLZ-06]

coverage:
  - id: D1
    description: "sil fan-analyze report writes one self-contained report.html (plots measured vs model with residual strips for sweep up/down, steps and start/stop of the fit and hold-out recordings, parameter table with provenance, verdict with one row per metric including the D-28 duty rows and the D-31 threshold-adjacent marks, inputs header with sha256s) and prints {out, report_sha256, verdict, holdout}, exit 0 whatever the verdict"
    requirement: ANLZ-06
    verification:
      - kind: unit
        ref: "go test -race -run 'TestReportStructure|TestReportResiduals|TestReportFailingVerdict|TestReportNoVerdictWithoutHoldout' ./internal/analyze/report/"
        status: pass
      - kind: integration
        ref: "go test -race -run TestFanAnalyzeReport ./internal/cli/"
        status: pass
    human_judgment: false
  - id: D2
    description: "The page has no http:// or https:// (also with the URL-sourced Noctua as base and a fan named with a URL), no source text, no path, host name, date or generation time; two renders are byte-identical and a golden file pins the bytes"
    requirement: ANLZ-06
    verification:
      - kind: unit
        ref: "go test -race -run 'TestReportNoNetworkRefs|TestReportDeterministic|TestReportEscapes|TestReportGolden' ./internal/analyze/report/"
        status: pass
    human_judgment: false
  - id: D3
    description: "Unobservable list with reasons (fit without base: ppr and the three datasheet values; never-stops fan: start duty, start delay, coast tau; flat parameters: the identifiability reason), base-vs-fitted table (assumed 1 -> measured 1.03, (copied)), the D-08 ppr warning at its 1.5 and 1/1.5 boundaries"
    requirement: ANLZ-06
    verification:
      - kind: unit
        ref: "go test -race -run 'TestReportUnobservableList|TestReportBaseVsFitted|TestReportPPRWarning' ./internal/analyze/report/"
        status: pass
    human_judgment: false
  - id: D4
    description: "Plot data decimated by min/max buckets to at most 5,000 points per series: 3,000, 4,999 and 5,000 points unchanged, 5,001 to 12,000 reduced with first, last and each bucket's extremes kept; a 5,990-window plot comes out at most 5,000"
    requirement: ANLZ-06
    verification:
      - kind: unit
        ref: "go test -race -run 'TestDecimate|TestReportDecimatesLongPlots' ./internal/analyze/report/"
        status: pass
    human_judgment: false
  - id: D5
    description: "report.html opens in headless Chrome with the network blocked from a file:// URL, draws 16 canvases (8 charts, 8 residual strips) with a hold-out recording and 8 without, makes no request but its own document and logs no console error"
    requirement: ANLZ-06
    verification:
      - kind: e2e
        ref: "make test-ui UI_RUN=TestReportOffline"
        status: pass
    human_judgment: false
  - id: D6
    description: "How the plots read to a person (axis ranges, colours, whether the residual strips are legible, the layout of the tables) was looked at in two screenshots but is a matter of taste no test asserts"
    requirement: ANLZ-06
    verification: []
    human_judgment: true
    rationale: "Visual adequacy of a report a maintainer reads in Phase 8; the automated checks prove it renders offline and holds the numbers, not that it is pleasant to read"

duration: 15min
completed: 2026-11-13
status: complete
---

# Phase 6 Plan 07: Offline report Summary

**`sil fan-analyze report` writes one reproducible report.html with the vendored uPlot inlined (banner stripped, MIT notice kept), measured-vs-model charts with residual strips for the fit and hold-out recordings, the parameter table, the unobservable list with reasons, the base-vs-fitted table, and a verdict recomputed through compare.Verify; it opens offline in headless Chrome with no request and no console error.**

## Performance

- **Duration:** about 15 min (measured from the first commit-ledger write, so reading the plan is not counted)
- **Started / completed:** 2026-11-13, 5 commits
- **Tasks:** 3 (Tasks 1 and 2 `tdd="true"` with RED commits first, Task 3 a browser test)
- **Files:** 10 created, 2 modified (12 of the 10 planned: `report-short-plan.toml` and `report.golden.html`'s companion fit.go wrapper were added)

## Accomplishments

- **Render / RenderWithVerdict:** replays the fan noise-free through `replay.Run` over each recording, reads sweep points over `estimate.Tail(span, 5 s)` (the shared clamp, so the golden plan's 4 s dwells are read over their own last 3 s), the other plots over 1 s windows every 0.5 s, runs `compare.Verify` on the hold-out recording, and renders with `html/template`. Without a hold-out the verdict element reads "no verdict" and there is no `holdout_` plot and no metric table.
- **Verdict table:** one row per `Verdict.Metrics` entry in verdict order with value, unit, limit, floor, k, repeatability and result, formatted by unit (rpm 1 decimal, seconds 3, duty and fraction 3). `start_duty` and `stop_duty` read unit duty, limit 0.020; on the Arctic hold-out `steady_up_0.12` carries "threshold-adjacent (D-31)" with floor 60.0; the skipped list holds no `steady_` entry.
- **Sections:** inputs and provenance header (names by base name, sha256s, plan, sample period, board and seed, tool, gaps, tolerance source and provisional flag, sil version), parameter table in `model.ValuePaths` order with `kind:source` (source texts never printed), warnings, unobservable list, base-versus-fitted table, one chart and one residual strip per plot.
- **Unobservable list (D-10, D-27):** fit's unobservable provenance entries plus the three datasheet values of a file without `[datasheet]`, each with its reason: the pulse-count reason for ppr, the Rev 3.3 reason for the datasheet paths, the never-stops reason for start duty, start delay and coast tau of a hold fan, `fit.Identify`'s reason for a flat value.
- **No-leak design:** the uPlot banner (the only `http` in the vendored JS) is stripped, `Render` refuses a script that still holds `http` or `</script`, the MIT notice goes in as `template.HTML`, user strings go through `noLinkText`, and a last guard fails the render if `http://` or `https://` is anywhere in the output.
- **Decimation:** `decimateIdx` keeps the first, the last and the min and max of each of the (5000-2)/2 buckets; the indexes come from the measured series and are applied to every series of the plot, so x stays shared.
- **CLI:** `ReportCmd`, atomic write, `{out, report_sha256, verdict, holdout}` on stdout, `report: wrote <out> (verdict PASS|FAIL|none)` on stderr, an in-sample note when the fan was fitted from the hold-out recording.

## Task Commits

1. RED, Task 1: `e2626ed` test: report and CLI tests against a stub Render and ReportCmd (fail on assertions: no uPlot, no verdict element, exit 1 "not implemented")
2. GREEN, Task 1: `0c8d18d` feat: Render, template, script, style, ReportCmd
3. RED, Task 2: `8f2b973` test: residuals, unobservable list, base vs fitted, ppr warning, decimation, golden (stub `decimate`, no sections: fail on assertions)
4. GREEN, Task 2: `eb70b73` feat: residual strips, unobservable and base-vs-fitted sections, warnings, decimation, golden file, `fit.PPRWarning`
5. Task 3: `81beb9c` test: TestReportOffline in headless Chrome

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] fit.PPRWarning exported**
- **Found during:** Task 2
- **Issue:** the plan says the report applies "the same ratio rule as fit" for D-08, but `pprWarning` is unexported and `fit.go` is not in the plan's file list; copying the rule would let the two drift.
- **Fix:** a four-line exported wrapper `fit.PPRWarning` that calls the unexported function.
- **Files modified:** internal/analyze/fit/fit.go
- **Commit:** eb70b73

### Plan details and interpretations

**2. `RenderWithVerdict` added next to `Render`.** The CLI result needs the verdict (pass, fail, and the hold-out flag) that the report shows; computing it a second time in the verb would run verify twice. `Render(in) ([]byte, error)` keeps its planned signature and calls it.

**3. The `holdout` result field is the verdict's own flag.** D-18 names `holdout` without a type; it is `true` for a real hold-out verdict, `false` when the fan was fitted from the hold-out recording (matches `verify`), `null` without `--holdout`.

**4. The golden plan is a committed file, not written by the test.** `testdata/report-short-plan.toml` (44 segments, 171 s, groups pass1..pass3) is loaded by `TestReportGolden` and by `TestReportOffline` through `measure.LoadPlanFile`; the golden test asserts 44 segments, 171 s and the three groups exactly as the plan wants, so there is one copy instead of two.

**5. CLI test uses the true Arctic as the fan for the pass case.** The plan says simulate, `fit --base`, then report. A full fit of the 1205 s default recording costs about 20 CPU seconds plain (06-06) and several times that under `-race`; the CLI test instead reports the true fan (verdict pass), a doubled-tau_up fan (verdict fail, exit 0), and a fan fitted by the real `fit` verb from the 99 s mini plan (verdict pass or fail, base-vs-fitted table present). The end-to-end chain with a real default-plan fit belongs to 06-08.

**6. Unobservable tests use short fits.** `TestReportUnobservableList` runs `fit.Run` on the 99 s mini plan (Arctic with and without base) and on a Noctua mini plan whose rest after the sweep down is 40 s: with the plan's 10 s rest the Noctua's coast has not settled and fit (correctly, 06-06's steadiness rule) does not call it a floor, so the never-stops reason would not apply.

**7. Tests added beyond the plan's list:** `TestReportDecimatesLongPlots` (a 5,990-window step plot through `Render`, T-06-17 end to end) and two CLI subtests (the tolerance file named by base name and sha256, `fan_toml_invalid`).

**8. [Process] TDD.** Plan type is `execute` with `tdd="true"` tasks, so there is no plan-level gate. Both TDD tasks have a RED commit before their GREEN commit, run against stubs and failing on the planned assertions (`TestReportDeterministic` was vacuously green against the stub, so a size check was added before commit). `gsd_run check tdd-red-evidence` was not run.

**Total deviations:** 1 auto-fixed (Rule 3), 7 plan details/interpretations. **Impact:** none on the plan's contracts; `report.Render`, the table and element ids, the plot ids and the CLI result fields are as named.

## Known Stubs

None.

## Threat Flags

None beyond the plan's register. T-06-15 (XSS through file-derived strings) is mitigated and tested with a `<script>` fan name; T-06-16 (disclosure) by base names only, no [sources] text and a determinism test that looks for the temp path, home directory, host name and any date; T-06-17 (plot size) by decimation and `TestReportDecimatesLongPlots`; T-06-18 (inlined script) by the refusal checks in `loadAssets`; T-06-SC by an unchanged `go.mod`/`go.sum`.

## Issues Encountered

- The golden file holds numbers printed from float64 maths on amd64 (rpm 1 decimal, seconds and duty 3). A platform whose compiler fuses multiply-add could differ in a last digit; the repo runs on amd64 only, and `-update` regenerates the file.
- The residual strip lets uPlot pick the y range, so a point at the extreme of its range sits on the plot edge. Cosmetic; left alone.
- Pre-existing, outside this plan: none seen in this run's `make check` (all packages green, 119 + 66 C++ tests passed).

## Verification

- `make test-pkg PKG='./internal/analyze/report/ ./internal/cli/ ./internal/analyze/fit/' RUN='TestReport|TestDecimate|TestFanAnalyzeReport|TestPPR|TestIdentify'`: ok under -race (report 11.5 s, cli 7.0 s, fit 35.8 s).
- `go test -count=1 -run '^TestReportGolden$' -v ./internal/analyze/report/`: PASS; golden 71,977 bytes (limit 300 KiB), verdict PASS, repeatability repeat_block with 3 pairs.
- `make test-pkg PKG=./ui/ RUN='TestVendorHashes|TestNoExternalRefs'`: ok (vendored files unchanged).
- `make test-ui UI_RUN='TestReportOffline'`: PASS both cases (16 and 8 canvases, only `file://` requests, no console error).
- `make check` (fmt-check, vet including the `sil_ui` and `sil_e2e` tags, `go test -race ./...`, C++ tests): rc 0; `make vet` ok; `git diff --exit-code go.mod go.sum` clean.
- `go list -deps ./internal/analyze/report/` lists neither internal/engine nor internal/supervisor.

## Next Phase Readiness

06-08 can call `report.Render` / the verb on a real fitted file in its chain test and read `unobservable` and `basefit` rows by table id. The report shows the provisional flag of the built-in tolerance; Phase 8 still has to freeze a tolerance file and pass it with `--tolerance`. The fan2 seed 26 band decision from 06-06 is still open for the maintainer.

## Self-Check: PASSED

All ten created files exist (report.go, report.html.tmpl, report.js, report.css, report_test.go, report.golden.html, report-short-plan.toml, analyze_report.go, analyze_report_test.go, uitest/report_test.go); commits e2626ed, 0c8d18d, 8f2b973, eb70b73 and 81beb9c are in `git log`; `make check` and `make test-ui UI_RUN=TestReportOffline` pass.
