---
phase: 08-arctic-p12-calibration
plan: 01
subsystem: analyze/calibration
tags: [calibration, real-bench, fan-analyze, fit, esp32-c6, arctic-p12-pro-pst-ln]

requires:
  - phase: 07-measuring-firmware-and-board-link
    provides: the measuring firmware, `sil fan-analyze run/fit/verify/report`, the Rev 4.0 bench
  - phase: 07.1-model-iteration-and-host-leg-follow-ups
    provides: F-02 threshold bracket, F-06/F-08/F-09 findings behind PD-02..PD-05
provides:
  - campaign inputs for the ARCTIC P12 Pro PST LN (base, cal-default and cal-holdout plans)
  - three real recordings r1, r2, r3 of plan cal-default as committed fixtures
  - fit-r1.toml, the promotion candidate (fit of r1 with the committed base)
  - 08-FINDINGS.md with gates 1-3, the PD-01..PD-10 register, the PD-02 amendment and the repeatability numbers
affects: [08-02, 08-04, 08-05, 08-06, 08-07]

plan_head_before: a645331ed2e5fe99c9f2d1e7a2763ebbdac981d1
plan_head_after: 37a9214d32d578e8c83110e21c79d459721ffd33
actuals:
  tokens: 15000   # chars/4 over the text diff (fixtures excluded: 3 x 1.5 MB byte copies of run output)
  tasks: 3
  commits: 5      # MEASURED: git rev-list --count a645331..37a9214

tech-stack:
  added: []
  patterns:
    - "campaign inputs committed before any recording is judged; the phase record (FINDINGS) committed before r1"
    - "frozen bench binary reports/08/sil for every run, fit, verdict and the holder"

key-files:
  created:
    - analyze/calibration/arctic-p12-pro-pst-ln/README.md
    - analyze/calibration/arctic-p12-pro-pst-ln/base.toml
    - analyze/calibration/arctic-p12-pro-pst-ln/plan-default.toml
    - analyze/calibration/arctic-p12-pro-pst-ln/plan-holdout.toml
    - analyze/calibration/arctic-p12-pro-pst-ln/fit-r1.toml
    - internal/analyze/measure/calibration_plans_test.go
    - internal/cli/analyze_cal_test.go
    - testdata/real/arctic-p12-pro-cal-default-r1.ndjson
    - testdata/real/arctic-p12-pro-cal-default-r2.ndjson
    - testdata/real/arctic-p12-pro-cal-default-r3.ndjson
    - .planning/phases/08-arctic-p12-calibration/08-FINDINGS.md
  modified:
    - testdata/real/README.md
    - internal/cli/analyze_real_test.go

key-decisions:
  - "PD-02 amended by the maintainer (2026-12-07): stop.duty is `measured` in fit-r1.toml (fit's own kind kept); start.duty stays the only `unobservable` threshold; base.toml unchanged; no r1 re-record"
  - "Downstream rule for 08-05/08-06: the promoted file inherits the start.duty unobservable line unchanged and stop.duty as measured from the fit"
  - "PD-01 fan substitution recorded as approved before r1 (delegation of 2026-12-07)"

requirements-completed: []

duration: ~110min of work plus about 3 x 24 min of bench time
completed: 2026-12-07
status: complete
---

# Phase 8 Plan 01: Real campaign of the ARCTIC P12 Pro PST LN Summary

**Three byte-identical real recordings (cal-default, 27,700 samples, 0 holes each) of the bench fan on the Rev 4.0 C6 board, a committed fit of r1 (stop.duty measured 0.08, start.duty unobservable 0.085), and the phase record with gates, decisions and repeatability, all before any tolerance or hold-out exists.**

## Accomplishments

- Campaign inputs committed first (base, `cal-default`, `cal-holdout`, README), the plans pinned segment for segment against the built-ins by `TestCalibrationPlansDeriveFromBuiltins`.
- Gate 1 and the approved fan substitution (PD-01, SUB verbatim) committed in 08-FINDINGS.md before r1 started; gate 2 passed as an automated probe before r1 (port 1 settled at 1960 rpm in [1400, 2600], ports 2-4 at 0).
- r1, r2, r3 recorded on the bench with one API client and the frozen `reports/08/sil` (built at `55caaa3`), each exit 0, 0 holes, preflight one fan on port 1 (r1 1970, r2 1962, r3 2000 rpm; ports 2-4 at 0). Stock-tach cross-check within 1 % in all three. No retry, no `.invalid` file.
- Fit of r1 with the committed base: `fit-r1.toml`, re-fitted in process and compared byte for byte by `TestCalibrationFitR1`.
- Repeat-block repeatability from `verify`: rms 10.12 / 9.61 / 9.66 rpm, steady 1.23 / 3.24 / 1.14 rpm, t90 0.23 / 0.37 / 0.18 s (r1 / r2 / r3). In line with the 07.1 expectation.
- In-sample verdict of fit-r1 against the provisional tolerance: FAIL 3 of 35 (steady_up_0.15 66 vs 60, start_duty_rms 82.2 vs 40, rms_windowed 55.9 vs 32). Information only, labelled so in FINDINGS.
- `GOFLAGS=-p=1 make check` passes on the final task commit.

## Task Commits

1. **Task 1 (tracer): inputs, gate 1, gate 2, r1, fit, verdict, report**
   - `4668685` feat: campaign inputs (base, cal plans, README, plan pin test)
   - `55caaa3` docs: gate 1, approved substitution (PD-01), criterion 3 decision, before r1
   - `ff0ceeb` feat: real recording r1 and its fit (plus PD-02 amendment in FINDINGS, `realFixtures` relaxed)
2. **Task 2: r2, r3 and the pins** - `a698385` test
3. **Task 3: FINDINGS completed** - `37a9214` docs

**Plan metadata:** the docs commit that carries this SUMMARY, STATE.md and ROADMAP.md.

## Files Created/Modified

See `key-files` above. Bench outputs (recordings, run/fit/verify JSON, report-r1.html, holder files) are in gitignored `reports/08/`.

## Decisions Made

- PD-02 amendment (see Deviations). Recorded with date and reason in 08-FINDINGS.md `## Decision amendments`.
- The fit's observations that sit far from the priors (tau_up/tau_down about 4.9 s, coast_tau 0.259 s, start delay 0.023 s, noise_rpm 4.9, up curve flat at 589 rpm for duty 0.09-0.2) are recorded as observations for the 08-05 review, not edited and not a finding.
- CAL-01 is deliberately not marked complete here: it closes when the measured fan is promoted into the library and the requirement text carries SUB (08-06, 08-07).

## Deviations from Plan

### Maintainer decision

**1. [PD-02 amendment, maintainer, 2026-12-07] stop.duty is `measured`, not `unobservable`**
- **Found during:** Task 1 step 7 (the kind-chain check stopped the plan, as the plan said to do).
- **Issue:** On r1 the fit pins stop.duty at 0.08 (kind `measured`); only start.duty is unobservable (one-sided bound). The plan's single-kind chain (`unobservable` for both) assumed F-02 holds for 25 s dwells.
- **Decision:** Option 1, relabel: `fit-r1.toml` keeps the fit's own kind. `base.toml` stays as committed; r1 is not re-recorded. Downstream, the promoted file inherits `start.duty` unobservable unchanged and `stop.duty` as measured from the fit.
- **Consequences for the plan's wording:** the acceptance line `"stop.duty" = "unobservable"` in fit-r1.toml and the Task 1 automated check that fit-r1.json lists both thresholds under `unobservable` are superseded by the amendment. `TestCalibrationFitR1` pins the amended chain (base: both `unobservable`; fit and re-fit: stop.duty `measured`, start.duty `unobservable`). 08-05 and 08-06 must read the amendment, not the PD-02 bullet.
- **Committed in:** `ff0ceeb` (FINDINGS amendment, test in `a698385`).

### Auto-fixed Issues

**2. [Rule 3 - Blocking] `realFixtures` required exactly three recordings**
- **Found during:** Task 1 step 8.
- **Issue:** `internal/cli/analyze_real_test.go` failed `TestRealFixturesScrubbed` as soon as a fourth `.ndjson` sat in `testdata/real`.
- **Fix:** it now requires the three Phase 7 recordings and allows more, so the campaign recordings are scanned by the same tests. The file was not in the plan's `files_modified`.
- **Verification:** `TestRealFixturesScrubbed` and `TestRealRecordings` pass with the bench environment loaded; `make check` passes.
- **Committed in:** `ff0ceeb`.

**3. [Plan wording] Two literal acceptance greps do not fit the committed base.toml**
- `! grep -qE 'ACFAN00120A|ACFAN00170A|95\.7' base.toml` matches the header comment that names the plain-P12 SKUs to say they are NOT the source (line 6); no plain-P12 value is in the file (P-07 holds: no 95.7 m3/h, airflow is the P12 Pro's 83 m3/h from the ACFAN00343A page).
- `grep -A1 '^\[stop\]' ... 'duty = 0.075'` fails because comment lines sit between the table header and `duty`; `[stop] duty = 0.075` and `[start] duty = 0.085` are in the file.
- Left as committed (maintainer: keep base.toml); the verifier should check the values, not the grep.

---

**Total deviations:** 1 maintainer decision, 1 auto-fix (Rule 3), 1 wording note.
**Impact on plan:** none on the measurement; the amended kind chain is carried in FINDINGS for 08-05/08-06.

## Issues Encountered

- The kind-chain check of step 7 stopped the first executor run; resumed after the maintainer's decision. The holder was still on after r1 and was stopped before r2 (one-client check: 0 connections), and restarted after r3 (start check: process alive, last.json empty, 1 connection). Events are copied verbatim in FINDINGS.
- Background waits are cut to 180 s by the harness; the runs were waited on with repeated short waits.

## Known Stubs

None.

## Threat Flags

None. No address, key, MAC, SSID or PSK is in any committed file (`TestRealFixturesScrubbed` with the bench environment loaded passes; FINDINGS checked for the host, the key and any IPv4).

## Next Phase Readiness

- r1..r3 and fit-r1 are committed; 08-04 (`fan-analyze repeat`) and 08-05 (tolerance pre-registration, hold-out, review) can build on them. The holder is on (fan held at 0 %); 08-05 must stop it per the holder-off procedure before the hold-out.
- Open carry for 08-05: the in-sample FAIL pattern (rms_windowed, start_duty_rms, steady_up_0.15) and the far-from-prior fitted values.

## Self-Check: PASSED

- Files: all key-files listed above exist (fixtures byte-identical to `reports/08` via `cmp`, sha lines present in `testdata/real/README.md`).
- Commits: `4668685`, `55caaa3`, `ff0ceeb`, `a698385`, `37a9214` are in `git log`.
- Tests: `TestCalibrationPlansDeriveFromBuiltins`, `TestCalibrationRecordings`, `TestCalibrationFitR1`, `TestRealFixturesScrubbed` pass; `GOFLAGS=-p=1 make check` exit 0.
