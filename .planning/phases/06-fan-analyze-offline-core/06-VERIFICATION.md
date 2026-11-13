---
phase: 06-fan-analyze-offline-core
verified: 2026-11-13T13:25:00Z
status: gaps_found
score: 4/5 must-haves verified
covered_files: ["README.md", "internal/analyze/compare/calibration_test.go", "internal/analyze/compare/compare.go", "internal/analyze/compare/compare_test.go", "internal/analyze/compare/fitted_calibration_test.go", "internal/analyze/compare/metrics.go", "internal/analyze/compare/repeat.go", "internal/analyze/compare/tolerance.go", "internal/analyze/compare/tolerance_test.go", "internal/analyze/estimate/estimate.go", "internal/analyze/fit/curves.go", "internal/analyze/fit/fit.go", "internal/analyze/fit/fit_test.go", "internal/analyze/fit/identify.go", "internal/analyze/fit/identify_test.go", "internal/analyze/fit/optimize.go", "internal/analyze/fit/recovery_test.go", "internal/analyze/measure/fakeboard.go", "internal/analyze/measure/fixtures_test.go", "internal/analyze/measure/measure.go", "internal/analyze/measure/measure_test.go", "internal/analyze/measure/plan.go", "internal/analyze/measure/plan_test.go", "internal/analyze/recording/recording.go", "internal/analyze/recording/recording_test.go", "internal/analyze/report/report.css", "internal/analyze/report/report.go", "internal/analyze/report/report.html.tmpl", "internal/analyze/report/report.js", "internal/analyze/report/report_test.go", "internal/analyze/report/testdata/report-short-plan.toml", "internal/cli/analyze.go", "internal/cli/analyze_chain_test.go", "internal/cli/analyze_fit.go", "internal/cli/analyze_fit_test.go", "internal/cli/analyze_record_test.go", "internal/cli/analyze_report.go", "internal/cli/analyze_report_test.go", "internal/cli/analyze_test.go", "internal/cli/analyze_verify_test.go", "internal/cli/libguard.go", "internal/engine/replay_equivalence_test.go", "internal/fanlib/marshal.go", "internal/replay/replay.go", "internal/replay/replay_test.go", "testdata/fans-v2/analyze-fan2.toml", "testdata/fans-v2/analyze-noctua.toml", "testdata/fans-v2/curve-test.toml", "testdata/fans-v2/load-test.toml", "testdata/fans-v2/s7-steady.toml", "testdata/fans-v2/startstop-test.toml", "uitest/report_test.go"]
covered_digest: "v2:sha256:bc9588e09cadc3ac5a10fb343215bd71d6c127df7ea8f1da3b7495217ea8a40e"
behavior_unverified: 0
overrides_applied: 0
gaps:
  - truth: "SC1: a recording with an unknown version or a malformed line is refused with a located error"
    status: partial
    reason: "Refusal with file:line works for an unknown rec_schema, a non-JSON body line, a sample line missing a key and an unknown line kind (all verified by running the built binary). A header line (line 1) that has no \"k\" key (`{}`, `null`, `{\"rec_schema\":1}`) is a malformed line that is NOT refused: addHeader dereferences a nil *string and the process panics with a Go stack trace and exit 2, no JSON error, for verify, fit and report alike. This is review finding CR-01, still open in 06-REVIEW-DISPOSITION.md. Reproduced by this verification, not taken from the review."
    artifacts:
      - path: "internal/analyze/recording/recording.go"
        issue: "line 351: `if *pr.K != \"hdr\"` with pr.K possibly nil; add() (line 286-291) does not nil-check it for line 1, while the body path (line 297) and explain() (line 325) do"
    missing:
      - "In addHeader, return errors.New(`line has no \"k\"`) when pr.K == nil before dereferencing (the fix given in 06-REVIEW.md CR-01)"
      - "Test rows in recording_test.go for line 1 = `{}`, `null` and `{\"rec_schema\":1}` asserting a *Error at line 1 and no panic; ideally a CLI-level row asserting recording_invalid exit 2"
deferred:
  - truth: "ANLZ-07: fitter recovers known parameters from synthetic-fan recordings against the model-backed fake board AND the host firmware"
    addressed_in: "Phase 7"
    evidence: "REQUIREMENTS.md maps ANLZ-07 to Phase 7 (Pending); its host-firmware leg needs the Go native API client (MEAS-05). The fake-board leg is exercised in Phase 6 as the acceptance test of ANLZ-04."
---

# Phase 6: fan-analyze Offline Core Verification Report

**Phase Goal:** The whole analysis chain (recording, replay, fit, verify, report) works offline against synthetic fans, so the acceptance mechanism is proven on the sim before any bench time is spent.
**Verified:** 2026-11-13T13:25:00Z
**Status:** gaps_found
**Re-verification:** No, initial verification

## Summary

The chain works end to end. I built `sil` into the scratchpad (no repo artifacts) and ran simulate, fit, verify (fitted fan, wrong fan, mutated fan) and report on the shipped Arctic and the pinned Noctua. I also ran the targeted test packages and the headless-Chrome offline report test. One of the five roadmap success criteria is only partly met, with one reproducible defect: SC1's "a malformed line is refused with a located error" has a panic path on a header line that has no `k`. The fix is small and the review already names it. Everything else holds, with a few warnings recorded below.

## Goal Achievement

### Observable Truths (ROADMAP success criteria are the contract)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | Recording of a synthetic fan from the model-backed fake board is a versioned NDJSON file that fit, verify and report read offline; unknown version or malformed line refused with a located error | PARTIAL, FAILED on one input class (BLOCKER) | `sil fan-analyze simulate --seed 33` wrote a `rec_schema:1` header line, `cmd` and `s` lines (12153 lines). fit, verify and report all read it. Located refusals verified on the built binary: `rec_schema 2` gives `recording_invalid` at `v2.ndjson:1`; a bad JSON line gives `:500`; a sample missing `n` gives `:500 sample line has no "n"`; an unknown kind gives `:700`. Line 1 = `{}`, `null` or `{"rec_schema":1}` gives `panic: runtime error: invalid memory address or nil pointer dereference` at recording.go:351, exit 2, no JSON. See Gaps. |
| 2 | Replay of a recording's duty sequence through the model gives the same trace sample for sample as the running engine on the Manual clock (one shared `model.Plant`) | VERIFIED | `TestReplayMatchesEngine` (internal/engine/replay_equivalence_test.go) passes under `-race`. It compares replay.Run output with the engine's emitted samples and rpm frames using `==` on every field, for both tach paths. Sharing confirmed in code: engine.go:362 and :1025, replay.go:64 and measure/fakeboard.go:42 all call `model.NewPlant`. |
| 3 | `fit` writes a schema 2 `fan.toml` from a template that the strict loader accepts, marks unobservable parameters, never writes into the shipped library; noisy synthetic fan recovers close to known values | VERIFIED (one warning, see W1) | Arctic seed 33 fit: tau_up 0.972 (true 1.0), tau_down 2.608 (2.5), coast_tau 6.001 (6.0), start.duty 0.1 (0.10), delay 0.441 (0.4), noise 20.2 (20.0). The fitted file was accepted by the strict loader (verify and report loaded it). Noctua fit marks start.duty, start.delay_s and coast_tau_s `unobservable` with the reason "a fan that never stops has no start or coast to observe". `--out fans/zz-test.toml` returns `library_write_refused`, and no file was created. The recovery-band suite (`internal/analyze/fit`) passes at default seeds. |
| 4 | `verify <fan.toml> <held-out recording>` prints a JSON verdict against `max(floor, k x repeatability)`; same estimator on both series; a deliberately wrong fan.toml fails | VERIFIED | Fitted Arctic vs held-out seed 133: `pass:true`, 37 metrics, each with limit, floor, k and repeatability, `holdout:true`. Noctua file vs Arctic recording: `pass:false`, `code:tolerance_exceeded` (steady_down_0.9 off by 162 rpm against a 60 limit). Fitted file with `tau_up_s = 9.9`: `pass:false`, exit 1. `estimate` is the one dwell-tail rule used by fit, compare and report. |
| 5 | `report` writes one self-contained `report.html` (inlined uPlot, no network reference) with measured vs model plots for sweep, step and start/stop, fitted parameters and the verdict; opens offline in a browser | VERIFIED (human look still pending, see below) | Generated a 96 KB `report.html`: uPlot 1.6.32 inlined, zero `http(s)://` or `//host` references, zero `<script src>`. It has 8 plot sections (sweep_up, sweep_down, step and startstop, each for the fit recording and the hold-out) plus the verdict, parameter, base-vs-fitted and unobservable sections. `go test -tags sil_ui -run Report ./uitest/` (headless Chrome, offline) passed. I took a headless screenshot: the verdict table, the parameter table and the sweep and step plots with residual strips render with measured vs model overlays. |

**Score:** 4/5 truths verified (SC1 partial). 0 behavior-unverified.

### Deferred Items

| # | Item | Addressed In | Evidence |
|---|------|--------------|----------|
| 1 | ANLZ-07, fit recovery against the host firmware | Phase 7 | REQUIREMENTS.md traceability row ANLZ-07 -> Phase 7, Pending. Not a Phase 6 requirement ID. |

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `internal/analyze/recording/recording.go` | Strict reader and writer | EXISTS, SUBSTANTIVE, WIRED, DEFECT | Used by every verb; one nil-deref path (CR-01) |
| `internal/analyze/measure/fakeboard.go`, `plan.go` | Model-backed fake board, plans | VERIFIED | Real `model.NewPlant`, drives simulate |
| `internal/replay/replay.go` | Engine-equivalent replay | VERIFIED | Passes the engine equivalence test |
| `internal/analyze/estimate/estimate.go` | Shared estimator | VERIFIED | Used by fit, compare and report |
| `internal/analyze/fit/*.go` | Fit core and identifiability | VERIFIED | Recovery observed on the CLI and in tests |
| `internal/fanlib/marshal.go`, `internal/cli/libguard.go` | Template writer, library guard | VERIFIED | Guard refused the write |
| `internal/analyze/compare/*.go` | Verify, tolerance, metrics | VERIFIED | Pass, fail and mutant behaviour observed |
| `internal/analyze/report/*` | Self-contained report | VERIFIED | Output inspected, offline test passes |
| `testdata/fans-v2/analyze-fan2.toml`, `analyze-noctua.toml` | Pinned fixtures | VERIFIED | Used by the chain tests and the Noctua run |
| `README.md` section | Documented flow | EXISTS | Not read in depth; the CLI flags I used match the help |

### Key Link Verification

| From | To | Via | Status |
|------|----|----|--------|
| `simulate` | recording writer | FakeBoard, then `recording` | WIRED |
| `fit`, `verify`, `report` | `recording.ReadFile`, then `recordingError` | strict reader, `recording_invalid` exit 2 | WIRED (except the CR-01 panic path) |
| `verify` | `model.Plant` through `replay` | the same constructor as the engine | WIRED |
| `fit` output | strict loader (`fanlib`) | verify and report load `fit.toml` | WIRED |
| `report` | vendored uPlot | inlined into HTML | WIRED |

### Data-Flow Trace (Level 4)

Report values trace to real data. The verdict metrics, parameters and plot series come from the recording and the replay, and the tables are populated with real numbers (see the screenshot). Nothing is hardcoded or static.

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| simulate then fit then verify, Arctic | built binary, seeds 33 and 133 | pass:true | PASS |
| Wrong fan fails | Noctua file vs Arctic holdout | pass:false, `tolerance_exceeded` | PASS |
| Mutant (tau_up 9.9) fails | verify | exit 1 | PASS |
| Library guard | fit `--out` into `fans/` | `library_write_refused` | PASS |
| Unknown version | verify with `rec_schema 2` | located `recording_invalid` | PASS |
| Malformed line 1 (`{}`, `null`, `{"rec_schema":1}`) | verify | nil-deref panic | FAIL |
| Packages `internal/analyze/...`, `replay`, `fanlib`, `model` and `engine` replay test | `go test -count=1` | all ok | PASS |
| Offline browser test | `go test -tags sil_ui -run Report ./uitest/` | PASS | PASS |

### Probe Execution

Step 7c: no probes declared for this phase (no `probe-*.sh` in the PLAN or SUMMARY files). SKIPPED.

### Requirements Coverage

| Requirement | Description | Status | Evidence |
|-------------|-------------|--------|----------|
| ANLZ-02 | Versioned NDJSON recording read offline by fit, replay and report | PARTIAL | Reader works; panic on a headerless-`k` line 1 (CR-01) |
| ANLZ-03 | Replay equals the engine on the Manual clock | SATISFIED | `TestReplayMatchesEngine` |
| ANLZ-04 | fit to a schema 2 fan.toml, template-written, strict-validated, never auto-promoted, unobservable marked | SATISFIED | CLI runs, guard, Noctua unobservable (see W1) |
| ANLZ-05 | verify against `max(floor, k x repeatability)`, same estimator | SATISFIED | CLI runs, wrong-fan and mutant failures |
| ANLZ-06 | report.html self-contained, plots, parameters, verdict | SATISFIED | Output and the offline test |

REQUIREMENTS.md marks all five `[x]` and "Complete". ANLZ-02 should not stay Complete while CR-01 is open. No orphans: ANLZ-07 is mapped to Phase 7, and no other ANLZ ID maps to Phase 6.

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| `internal/analyze/recording/recording.go` | 351 | nil-pointer dereference on hostile or corrupt input | BLOCKER | Breaks SC1; crashes instead of a located error |
| Debt markers (TBD, FIXME, XXX) | n/a | none found in phase implementation files | none | |

### Warnings (do not block; see 06-REVIEW.md for detail)

- **W1, Arctic seed 33 `stop.duty` is written `unobservable`.** Reproduced: `fit --base arctic --seed 33` gives `stop.duty = 0.05 # unobservable`, reason "the ramp cannot separate duty 0.05 from 0.06: the fit objective differs by 0 noise variances (< 20)". The plan truth in 06-06 says stop duty is measured on every Arctic and fan2 seed because the default plan observes the stop, and with `unobservable` reserved for the never-stops fixture. At seeds 21..40 this fails for 1 fit of 40 (the exactly-tied scan, a false positive of the flatness rule), so that internal bar is not met. I do not count it as an SC3 failure. SC3 and ANLZ-04 require that unobservable parameters be marked, and a false `unobservable` is the safe direction: the base value (the true 0.05 here) is copied, nothing wrong is marked measured, and verify passes. It is a quality gap in `fit.Identify`'s scan-tie handling. It is also not covered by the maintainer's acceptance, which covers the fan2 low-end curve miss only. The report text for this case ("moving that value alone changes the fit objective by 308 and 534 noise variances") reads as if the value were well pinned and contradicts the reason. The decision is yours: fix the tie rule, or accept it as a known flake alongside the fan2 one.
- **W2, Maintainer-accepted known flake (fan2 curve points).** 2 of 440 fan2 curve points (seed 26 duty 0.20, seed 34 duty 0.15) miss the strict 30 rpm band by 2 to 4 rpm at seeds 21..40. Accepted on 2026-11-13, recorded in `deferred-items.md`. Not counted against the goal. Note that the margins are thin and the 5 s dwell tail at the lowest curve points is the cause.
- **W3, Thin mutant margins** (`deferred-items.md`): fitted Arctic with `tau_up x2` is caught by `rms_windowed` at only 1.01x to 1.07x of its limit, and "curves swapped" at 1.10x to 1.19x. The mechanism works, but a modest fit change could flip these. The tolerance is marked provisional in the report.
- **W4, WR-01 (review), output path may equal an input.** `fit rec.ndjson --out rec.ndjson` would overwrite the measurement. Phase 7 makes recordings costly, so fix it before bench time.
- **W5, WR-02 (review), the reader does not check cmd duty against the plan segment duty.** A mismatch is scored under the wrong role without an error.
- **W6, WR-03 and WR-04 (review).** `start_latency` reuses the t90 repeatability (`k = 0` by default, so latent only); verify maps a no-scorable-segment error to a fan-file `invalid_argument` instead of `recording_invalid`.
- **W7, IN-06.** The calibration tests that guard `DefaultTolerance` are skipped unless `SIL_ANALYZE_SEEDS>=20`, so `make test` does not exercise them. 06-REVIEW-DISPOSITION.md shows all 12 findings still `open`, with none triaged.

### Human Verification (report.html)

The 06-08 human-check (open `report.html` in a real browser) is still pending. For this verification I rendered it myself in headless Chrome and read the screenshot, and it looks right: tables populated, measured (red) vs model (blue) overlays, residual strips. The verdict and the unobservable section also render. Because status is `gaps_found`, which has precedence over `human_needed`, this is not gating the verdict. A person should still glance at the page in a desktop browser (hover legends, the layout of the long plot sections) before Phase 7.

## Gaps Summary

One gap blocks the phase goal. SC1 promises that a malformed recording line is refused with a located error. The reader does this for every case I tried except a first line that has no `"k"`, where it panics (CR-01, reproduced on the built binary). Since Phase 7 will feed this reader real-board recordings, this is the trust boundary and the fix is a three-line nil check plus test rows. After that fix, I expect the phase to pass. The warnings above (especially W1, W4 and W5) can be handled in the same gap-closure pass or accepted explicitly; none of them blocks goal achievement on its own.

Suggested command: `/gsd-plan-phase 6 --gaps`.

---

_Verified: 2026-11-13T13:25:00Z_
_Verifier: Claude (gsd-verifier)_
