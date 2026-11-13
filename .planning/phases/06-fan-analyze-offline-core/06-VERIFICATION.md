---
phase: 06-fan-analyze-offline-core
verified: 2026-11-13T22:47:00Z
status: human_needed
score: 5/5 must-haves verified
covered_files: [".planning/phases/06-fan-analyze-offline-core/06-01-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-01-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-02-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-02-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-03-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-03-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-04-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-04-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-05-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-05-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-06-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-06-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-07-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-07-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-08-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-08-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-09-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-09-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-10-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-10-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-11-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-11-SUMMARY.md", ".planning/phases/06-fan-analyze-offline-core/06-12-PLAN.md", ".planning/phases/06-fan-analyze-offline-core/06-12-SUMMARY.md", "README.md", "internal/analyze/compare/calibration_test.go", "internal/analyze/compare/compare.go", "internal/analyze/compare/compare_test.go", "internal/analyze/compare/fitted_calibration_test.go", "internal/analyze/compare/metrics.go", "internal/analyze/compare/repeat.go", "internal/analyze/compare/tolerance.go", "internal/analyze/compare/tolerance_test.go", "internal/analyze/estimate/estimate.go", "internal/analyze/fit/curves.go", "internal/analyze/fit/fit.go", "internal/analyze/fit/fit_test.go", "internal/analyze/fit/identify.go", "internal/analyze/fit/identify_test.go", "internal/analyze/fit/optimize.go", "internal/analyze/fit/recovery_test.go", "internal/analyze/measure/fakeboard.go", "internal/analyze/measure/fixtures_test.go", "internal/analyze/measure/measure.go", "internal/analyze/measure/measure_test.go", "internal/analyze/measure/plan.go", "internal/analyze/measure/plan_test.go", "internal/analyze/recording/recording.go", "internal/analyze/recording/recording_test.go", "internal/analyze/report/report.css", "internal/analyze/report/report.go", "internal/analyze/report/report.html.tmpl", "internal/analyze/report/report.js", "internal/analyze/report/report_test.go", "internal/analyze/report/testdata/report-short-plan.toml", "internal/apperr/codes.go", "internal/cli/analyze.go", "internal/cli/analyze_chain_test.go", "internal/cli/analyze_fit.go", "internal/cli/analyze_fit_test.go", "internal/cli/analyze_outpath_test.go", "internal/cli/analyze_record_test.go", "internal/cli/analyze_report.go", "internal/cli/analyze_report_test.go", "internal/cli/analyze_test.go", "internal/cli/analyze_verify_test.go", "internal/cli/libguard.go", "internal/engine/replay_equivalence_test.go", "internal/fanlib/marshal.go", "internal/replay/replay.go", "internal/replay/replay_test.go", "testdata/fans-v2/analyze-fan2.toml", "testdata/fans-v2/analyze-noctua.toml", "testdata/fans-v2/curve-test.toml", "testdata/fans-v2/load-test.toml", "testdata/fans-v2/s7-steady.toml", "testdata/fans-v2/startstop-test.toml", "uitest/report_test.go"]
covered_digest: "v2:sha256:184df2c34ef1aac6247fdd2d89ea139f8fdabc0b77f52a5f08172e4fa9b2ffdb"
behavior_unverified: 0
overrides_applied: 0
re_verification:
  previous_status: gaps_found
  previous_score: 4/5
  gaps_closed:
    - "SC1: a recording whose first line has no \"k\" ({}, null, {\"rec_schema\":1}) panicked instead of a located refusal (CR-01), closed by 06-09"
  gaps_remaining: []
  regressions: []
deferred:
  - truth: "ANLZ-07: fitter recovers known parameters from synthetic-fan recordings against the model-backed fake board AND the host firmware"
    addressed_in: "Phase 7"
    evidence: "REQUIREMENTS.md maps ANLZ-07 to Phase 7 (Pending); ROADMAP Phase 7 lists ANLZ-07 and success criterion 6. Its host-firmware leg needs the Go native API client (MEAS-05). The fake-board leg runs in Phase 6 as the acceptance test of ANLZ-04."
  - truth: "Synthetic seed and margin items: fan2 seeds 26 and 34, tau_up x2 and curves-swapped mutant margins, Arctic seed 28 stop duty unobservable"
    addressed_in: "Phase 7 (on real data)"
    evidence: "Maintainer-approved scope correction 2026-11-13 (ROADMAP Phase 6 'Scope correction', D-33..D-35, forensics report-20261113-2330.md), recorded in deferred-items.md 'Gap closure (06-09..06-12)'. Regression checks of the tooling, not acceptance of real fans; not gaps."
human_verification:
  - test: "Open report.html (for example `sil fan-analyze simulate` then `fit`, then `report ... --holdout ... --base ...`, or the 06-08 smoke report) in a desktop browser with the network off"
    expected: "Inputs header, the four plot groups with residual strips for the fit and the hold-out recordings, the parameter table, the base-vs-fitted table, the unobservable list and the PASS verdict are readable and plausible; legends and hover work; long plot sections lay out sensibly"
    why_human: "Planned end-of-phase human-check from 06-08-PLAN.md task 2 (`<human-check>`). Visual appearance and readability cannot be verified by grep. Automated evidence is strong (offline headless-Chrome test passes, report is 95,578 B with 0 http(s) references and 0 `<script src>`), but the plan deliberately reserved the look for a person."
---

# Phase 6: fan-analyze Offline Core Verification Report

**Phase Goal:** The whole analysis chain (recording, replay, fit, verify, report) works offline against synthetic fans, so Phase 7 can feed it real recordings from the first bench session on. (Reworded 2026-11-13 by the scope correction. The original wording was "...so the acceptance mechanism is proven on the sim before any bench time is spent".)
**Verified:** 2026-11-13T22:47:00Z
**Status:** human_needed
**Re-verification:** Yes, after gap closure (plans 06-09..06-12). Initial verification (status gaps_found, 4/5) is kept below under "History".

## Summary

All five roadmap success criteria now hold. The one real defect of the first pass (SC1: a first line without `"k"` panicked) is fixed and I reproduced the fix on a freshly built binary, on 11 spellings of a bad first line through verify, fit and report, plus the other refusal classes. All five requirement IDs are accounted for. No gap remains. The only open item is the plan-declared end-of-phase human look at `report.html` in a desktop browser, which by the status decision tree (rule 2) makes the status `human_needed` instead of `passed`. In the first pass this item was masked by `gaps_found` precedence.

Scope was applied as the maintainer decided on 2026-11-13: the synthetic seed misses (fan2 seeds 26 and 34), the thin mutant margins (`tau_up x2`, curves swapped) and Arctic seed 28's unobservable stop duty are regression-check items recorded in `deferred-items.md`. They are not reported as gaps and I ask for no further tuning.

## Goal Achievement

### Observable Truths (ROADMAP success criteria are the contract)

| # | Truth | Status | Evidence (what I ran) |
|---|-------|--------|-----------------------|
| 1 | A recording of a synthetic fan from the model-backed fake board is a versioned NDJSON file that `fit`, `verify` and `report` read offline; an unknown version or a malformed line is refused with a located error | VERIFIED (was PARTIAL) | Built `sil` from HEAD 7c967c9 into the scratchpad. `simulate --seed 33` wrote a `rec_schema:1` file (12,153 lines) that fit, verify and report all read. **Old gap reproduced as closed:** first line `{}`, `null`, `{"rec_schema":1}`, `{"k":null,"rec_schema":1}` each give `recording_invalid` at `file:1` "line has no \"k\"", exit 2, one JSON error value, no `panic`/`goroutine` text, through verify, fit and report (12 cells), and no `--out` file is written. Further first lines: `[]`, `"x"`, `1`, `{"k":5}` give a located "not a valid JSON object" at line 1; `{"k":"hdr"}` and `{"k":"hdr","rec_schema":null}` give "header has no rec_schema"; `{"k":"s","n":1}` gives "first line must be the header". Other classes, all located: empty file (line 0), `rec_schema 2` (line 1), bad JSON at line 500, `{}` and `null` mid-file at line 500 ("line has no k"), unknown kind `zz` at 500, truncated file (line 9), second header (line 12154), a cmd duty of 0.5 against the plan's 0.05 at line 386 (WR-02). |
| 2 | Replaying a recording's duty sequence through the model gives the same trace, sample for sample, as the running engine on the Manual clock (one shared `model.Plant`) | VERIFIED | `go test -race -run TestReplayMatchesEngine -v ./internal/engine/` passes (pulse_tach and ideal_tach). Sharing confirmed in code: `model.NewPlant` is called by engine.go:362 and :1025, replay.go:64 and measure/fakeboard.go:42. |
| 3 | `fit` writes a schema 2 `fan.toml` from a template the strict loader accepts, marks unobservable parameters, never writes into the shipped library; a noisy synthetic fan recovers close to the known values | VERIFIED | Arctic seed 33 fit: tau_up 0.972 (true 1.0), tau_down 2.608 (2.5), coast_tau 6.001 (6.0), start.duty 0.1, delay 0.441 (0.4), noise 20.2 (20.0); **`stop.duty = 0.05 # measured`** (W1 of the first pass is fixed; previously written `unobservable`). The file was accepted by the strict loader (verify and report loaded it). Noctua (`analyze-noctua.toml`, seed 5): `start.duty`, `start.delay_s`, `dynamics.coast_tau_s` written `unobservable`. `fit --out fans/zz-test.toml` gives `library_write_refused`, and nothing appears in `fans/` (`git status` clean). |
| 4 | `verify <fan.toml> <held-out recording>` prints a JSON verdict against `max(floor, k x repeatability)`, same estimator on both series, and a deliberately wrong `fan.toml` fails | VERIFIED | Fitted Arctic against hold-out seed 133: `pass:true`, `holdout:true`, 36 metrics each with value, limit, floor, k, repeatability. Noctua file against the Arctic hold-out: `pass:false`, `code:tolerance_exceeded`, exit 1 (steady_down_0.85 off by 156 rpm against 60). Fitted file with `tau_up_s = 9.9`: `pass:false`, exit 1. `start_latency` now carries k 0, repeatability 0, limit = floor (0.5 s) (WR-03). A recording with nothing to score (0.5 s rest-only) gives `recording_invalid` naming the recording, exit 2 (WR-04). |
| 5 | `report` writes one self-contained `report.html` (inlined uPlot, no network reference) with measured vs model plots for sweep, step and start/stop, fitted parameters and the verdict; opens offline | VERIFIED (human look pending, see Human Verification) | `report ... --holdout ... --base ...` wrote 95,578 B: 0 `http(s)://`, 0 `<script src=`, 8 `class="plot"` with ids sweep_up, sweep_down, step, startstop for the fit recording and the same four for the hold-out; verdict section (PASS), parameter and unobservable sections present. `go test -tags sil_ui -count=1 -run Report ./uitest/` (headless Chrome, offline) passes, both subtests, not skipped. |

**Score:** 5/5 truths verified. 0 behavior-unverified. 0 overrides.

Behavior-dependent truths: SC2 asserts an equivalence (state-transition) invariant and is backed by a passing behavioral test (`TestReplayMatchesEngine`), not presence alone. No coincidental-reliance flags.

### Deferred Items

| # | Item | Addressed In | Evidence |
|---|------|--------------|----------|
| 1 | ANLZ-07, fit recovery through the host firmware | Phase 7 | REQUIREMENTS.md ANLZ-07 -> Phase 7 Pending; ROADMAP Phase 7 criterion 6 |
| 2 | fan2 seeds 26 and 34 band misses; `tau_up x2` (1.01x to 1.07x) and curves-swapped (1.10x to 1.19x) mutant margins; Arctic seed 28 `stop.duty` unobservable | Phase 7, on real data | Maintainer scope decision 2026-11-13; `deferred-items.md` "Gap closure (06-09..06-12)". Accepted, not gaps |

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `internal/analyze/recording/recording.go` | Strict reader and writer | VERIFIED | `addHeader` (l.349-) nil-checks `pr.K` before dereference; body path and `explain()` already did. Used by every verb. |
| `internal/analyze/measure/fakeboard.go`, `plan.go` | Model-backed fake board, plans | VERIFIED | Real `model.NewPlant`; drives `simulate` |
| `internal/replay/replay.go` | Engine-equivalent replay | VERIFIED | Passes the engine equivalence test |
| `internal/analyze/estimate/estimate.go` | Shared estimator | VERIFIED | Used by fit, compare and report |
| `internal/analyze/fit/*.go` | Fit core, identifiability, whole-recording stop profile | VERIFIED | Seed 33 stop measured; `TestRecoveryThresholds` at 20 seeds passes |
| `internal/fanlib/marshal.go`, `internal/cli/libguard.go` | Template writer, library guard, out-is-input guard | VERIFIED | `library_write_refused` and `input_write_refused` both observed |
| `internal/analyze/compare/*.go` | Verify, tolerance, metrics | VERIFIED | Pass, fail, mutant and sentinel behaviour observed |
| `internal/analyze/report/*` | Self-contained report | VERIFIED | Output inspected, offline test passes |
| `testdata/fans-v2/analyze-fan2.toml`, `analyze-noctua.toml` | Pinned fixtures | VERIFIED | Noctua fixture drove the unobservable run |
| `README.md` | Documented flow and gap-fix rules | VERIFIED | Lines 448 (0.005 cmd rule), 466 and 515 (`input_write_refused`), 483 and 499 (`start_latency.k = 0`) |

### Key Link Verification

| From | To | Via | Status |
|------|----|----|--------|
| `simulate` | recording writer | FakeBoard, then `recording` | WIRED |
| `fit`, `verify`, `report` | `recording.ReadFile`, `recordingError` | strict reader, `recording_invalid` exit 2 | WIRED, including the first-line-without-k path (was NOT_WIRED for that input) |
| `verify`, `fit`, `report`, `simulate` | `input_write_refused` | `os.SameFile` check before any read or write | WIRED (own-recording and symlinked `--out` both refused, input sha256 unchanged; `simulate --out <fan file>` refused) |
| `verify` | `model.Plant` through `replay` | same constructor as the engine | WIRED |
| `fit` output | strict loader (`fanlib`) | verify and report load the fitted file | WIRED |
| `report` | vendored uPlot | inlined into HTML | WIRED |

### Data-Flow Trace (Level 4)

Report values trace to the recording, the replay and the fitted file; tables contain real numbers, and the golden test pins them. The one cell that changed in 06-11 (start_latency repeatability 0.410 to 0.000) is intentional. Nothing static or hardcoded. FLOWING.

### Behavioral Spot-Checks (run by me on the built binary)

| Behavior | Command (abridged) | Result | Status |
|----------|--------------------|--------|--------|
| simulate, fit, verify, report on Arctic | seeds 33 and 133 | pass:true, 95,578 B report | PASS |
| CR-01 first-line cases x verify, fit, report | 11 spellings | all `recording_invalid` at line 1, exit 2, no panic | PASS |
| other SC1 refusals | empty, schema 2, bad JSON, mid-file `{}`/`null`, unknown kind, truncated, second header, cmd duty off plan | all located `recording_invalid`, exit 2 | PASS |
| wrong fan fails | Noctua file vs Arctic hold-out | `tolerance_exceeded`, exit 1 | PASS |
| mutant fails | `tau_up_s = 9.9` | `pass:false`, exit 1 | PASS |
| library guard | `fit --out fans/zz-test.toml` | `library_write_refused`, no file | PASS |
| out-is-input guard | `fit --out` own recording, symlink to it, `simulate --out` fan file | `input_write_refused`, bytes unchanged | PASS |
| nothing-to-score | verify on 0.5 s rest-only recording | `recording_invalid`, exit 2 | PASS |
| Noctua unobservable | fit on `analyze-noctua.toml` seed 5 | start.duty, start.delay_s, coast_tau_s `unobservable` | PASS |
| `go vet` and `gofmt -l` | analyze, cli, internal, cmd | clean | PASS |
| targeted packages | `go test -count=1 ./internal/analyze/... ./internal/replay/ ./internal/fanlib/ ./internal/apperr/ ./internal/cli/` | all ok | PASS |
| `TestReplayMatchesEngine` | `-race`, internal/engine | pass | PASS |
| `TestReadRefuses` kind-less rows, `TestReadFileKindlessHeader`, `TestReadCmdDutyMatchesPlan` | `internal/analyze/recording` | pass | PASS |
| threshold test, 20 seeds | `SIL_ANALYZE_SEEDS=20 go test -run '^TestRecoveryThresholds$' ./internal/analyze/fit/` | ok, 87.5 s | PASS |
| offline browser test | `go test -tags sil_ui -run Report ./uitest/` | PASS | PASS |

I did not re-run the full `make check`, the full 30-minute 20-seed `TestRecoveryBands`, or the full `internal/engine` and `internal/web` packages. Those results are taken from 06-12-SUMMARY.md and deferred-items.md (including the known timing flakes in engine and web under parallel load, which are not Phase 6 code).

### Probe Execution

Step 7c: no `probe-*.sh` declared in any PLAN or SUMMARY of this phase. SKIPPED.

### Requirements Coverage

Requirement IDs from PLAN frontmatter: 06-01 [ANLZ-02, 03, 05]; 06-02 [ANLZ-02]; 06-03 [ANLZ-03]; 06-04 [ANLZ-04]; 06-05 [ANLZ-05]; 06-06 [ANLZ-04]; 06-07 [ANLZ-06]; 06-08 [ANLZ-02..06]; 06-09 [ANLZ-02]; 06-10 [ANLZ-04]; 06-11 [ANLZ-05, 06]; 06-12 [ANLZ-02..06]. Union equals the ROADMAP list, ANLZ-02..06.

| Requirement | Source Plans | Description | Status | Evidence |
|-------------|--------------|-------------|--------|----------|
| ANLZ-02 | 06-01, 06-02, 06-08, 06-09, 06-12 | Versioned NDJSON recording read offline by fit, replay and report | SATISFIED (was PARTIAL) | Reader refuses every malformed class with a located error, including a kind-less first line; reproduced |
| ANLZ-03 | 06-01, 06-03, 06-08, 06-12 | Replay equals the engine on the Manual clock | SATISFIED | `TestReplayMatchesEngine` under `-race` |
| ANLZ-04 | 06-04, 06-06, 06-08, 06-10, 06-12 | fit to schema 2 `fan.toml`, template-written, strict-validated, never auto-promoted, unobservable marked | SATISFIED | CLI runs, library guard, Noctua unobservable, seed 33 stop measured |
| ANLZ-05 | 06-01, 06-05, 06-08, 06-11, 06-12 | verify against `max(floor, k x repeatability)`, same estimator | SATISFIED | pass, wrong-fan and mutant behaviour reproduced |
| ANLZ-06 | 06-07, 06-08, 06-11, 06-12 | self-contained `report.html` with plots, parameters, verdict | SATISFIED | output inspected, offline test passes |

REQUIREMENTS.md shows ANLZ-02..06 `[x]` and Complete (lines 35-39, 103-107), now consistent with the evidence. ANLZ-07 stays Pending and is mapped to Phase 7. **Orphaned requirements: none.** No other ANLZ ID maps to Phase 6.

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| (phase implementation files under internal/analyze, internal/replay, internal/cli/analyze*.go, libguard.go, fanlib/marshal.go, report assets) | n/a | `TBD`/`FIXME`/`XXX`: none; `TODO`/`HACK`/`PLACEHOLDER`/`not yet implemented`: none | none | Debt-marker gate clear |
| `internal/analyze/recording/recording.go` | 351 | former nil dereference | resolved | Fixed in 6eee951 |

Info-level items still open by maintainer decision (06-REVIEW-DISPOSITION.md: 5 fixed, 7 deferred, 0 open of 12): IN-01..IN-07. Two are user-visible and worth a note for later: IN-04, the `sil fan-analyze --help` summary still says "simulate a synthetic recording, verify a fan file against a recording" and omits fit and report (I saw it in `--help`); IN-06, the calibration tests that guard `DefaultTolerance` are skipped unless `SIL_ANALYZE_SEEDS>=20` (I ran the threshold test with 20 seeds myself). Neither affects a success criterion.

### Human Verification Required

#### 1. report.html in a desktop browser, network off

**Test:** Generate a report (`sil fan-analyze simulate` for a fit recording and a hold-out, `fit --base`, then `report <fit.toml> --fit <rec> --holdout <hold> --base <base.toml> --out report.html`) and open it in a normal desktop browser with the network off.
**Expected:** Inputs header; four plot groups (sweep up, sweep down, step, start/stop) with residual strips for both the fit and the hold-out recordings; parameter table; base-vs-fitted table; unobservable list; PASS verdict. Everything readable and plausible, legend and hover behave, long sections lay out sensibly.
**Why human:** This is the planned end-of-phase human-check from 06-08-PLAN.md (task 2 `<human-check>`), which the plan chose to defer to the end rather than block on. The visual quality of a page cannot be checked with grep. The automated side is solid (offline Chrome test, no network references, populated tables), so the risk is low; a person should still glance at it before Phase 7 builds on it.

### Gaps Summary

None. The single gap of the first pass is closed and re-verified by running the binary. The remaining item is the human look above.

---

## History

### Initial verification (2026-11-13T13:25:00Z), status gaps_found, 4/5

Kept as found. Everything below was observed by that first pass; the "Now" column is this pass.

**Gap (SC1, BLOCKER, partial):** a header line (line 1) with no `"k"` (`{}`, `null`, `{"rec_schema":1}`) was not refused: `addHeader` dereferenced a nil `*string` (recording.go:351) and the process panicked with a Go stack trace and exit 2, no JSON error, for verify, fit and report alike (review finding CR-01). Other refusals (`rec_schema 2` at `:1`, bad JSON at `:500`, a sample missing `n` at `:500`, unknown kind at `:700`) worked.
Missing then: a nil check in `addHeader` and test rows for line 1 = `{}`, `null`, `{"rec_schema":1}`, ideally a CLI-level row.
**Now: closed** by 06-09 (RED 0ef0f3c, fix 6eee951, every spelling e35bef9); tests present and passing, behaviour reproduced above.

**Warnings of the first pass:**

| ID | First-pass finding | Now |
|----|--------------------|-----|
| W1 | Arctic seed 33 `stop.duty` written `unobservable` (exactly tied scan, 1 of 40 fits) | Fixed by 06-10 (whole-recording stop profile): seed 33 now writes `stop.duty = 0.05 # measured`, reproduced. One new honest unobservable, Arctic seed 28 (gap -4.17 noise variances), is maintainer-accepted; acceptance bar of `TestRecoveryThresholds` is "nothing flat is written measured and every measured stop is in band", which passes at 20 seeds. The report's unobservable text was made honest by 06-11. |
| W2 | fan2 seeds 26 and 34 curve points miss the strict 30 rpm band by 2 to 4 rpm | Accepted (maintainer, 2026-11-13); in `deferred-items.md`; not a gap |
| W3 | Thin mutant margins (`tau_up x2` 1.01x to 1.07x, curves swapped 1.10x to 1.19x) | Accepted; rms floor and k deliberately not loosened; not a gap |
| W4 | `fit rec.ndjson --out rec.ndjson` would overwrite the measurement (WR-01) | Fixed by 06-12: `input_write_refused`, exit 1, `os.SameFile` (symlink, hard link, spelling, `--force-library`); reproduced for fit and simulate, bytes unchanged |
| W5 | Reader did not check cmd duty against the plan segment duty (WR-02) | Fixed by 06-09 (`cmdDutyTol` 0.005); reproduced (line 386 refused). The optional dwell-spacing warning was not added (recorded) |
| W6 | `start_latency` reused the t90 repeatability (WR-03); no-scorable-segment mapped to a fan-file error (WR-04) | Fixed by 06-11: start_latency limit = floor_s, k 0, repeatability 0; nothing-to-score is `recording_invalid` naming the recording. Reproduced |
| W7 | Calibration tests that guard `DefaultTolerance` skipped by default (IN-06); dispositions all open | Dispositions now triaged (5 fixed, 7 deferred, 0 open). IN-06 itself stays deferred by maintainer decision; I ran the 20-seed threshold test myself |

**First-pass truth table:** SC1 PARTIAL; SC2 to SC5 VERIFIED (same evidence classes as above). ANLZ-02 PARTIAL, ANLZ-03..06 SATISFIED; REQUIREMENTS.md had marked all five Complete while CR-01 was open, which the gap-closure pass has since made consistent.

**First-pass human-verification note:** the 06-08 human-check (open `report.html` in a real browser) was pending and, because gaps_found has precedence over human_needed, not gating. It is the same item that now sets the status.

---

_Verified: 2026-11-13T22:47:00Z_
_Verifier: Claude (gsd-verifier)_
