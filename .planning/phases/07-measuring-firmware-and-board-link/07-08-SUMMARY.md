---
phase: 07-measuring-firmware-and-board-link
plan: 08
subsystem: real-recordings
tags: [bench, arctic-p12-pro, fixtures, findings, fit, verify, report, meas-01, meas-03, meas-06]
status: complete

requires:
  - phase: 07-07
    provides: "fail-safe on client loss shown on the board, 07-SPIKES.md decisions, the board running the measuring firmware"
  - phase: 07-06
    provides: "run defaults 50 ms x 10, first flash, spikes S0..S3, S5, S6"
  - phase: 07-05
    provides: "the bare `sil fan-analyze run` (NativeBoard, Meter)"
  - phase: 06
    provides: "recording format, fit, verify, report"
provides:
  - "testdata/real/: two real Arctic P12 Pro PST LN recordings (default and holdout plans, 24100 and 22700 samples, 0 holes), byte-identical to what `run` wrote, sha256 in README.md"
  - "internal/cli/analyze_real_test.go: TestRealFixturesScrubbed and TestRealRecordings (fit, verify on both, report with hold-out) in every make check"
  - "07-FINDINGS.md: delivered / fan / first-segment / repeatability / verdicts / misfits F-01..F-10 with dispositions, stop-duty data for 07-11, rec_schema and plan-timing decisions, D-13 follow-up, the maintainer decision and the inputs for 07-09 and 07-11"
affects: [07-09, 07-11, 07-12, 08]

actuals:
  tokens: 11000    # chars/4 over the added lines of the plan commits, the two fixtures excluded (they add 2.6 MB, about 650000 tokens by the same scale; data, not authored text)
  tasks: 3
  commits: 3
plan_head_before: 2e0ebf4426c437cb9c00f3dcad6954b04835ef2d
plan_head_after: c0257c8

tech-stack:
  added: []
  patterns:
    - "Real recordings are committed untouched as regression fixtures; a scrub test scans every byte and pins each file's sha256 against the README"
    - "Findings carry an id, evidence and a disposition (fix-now / decimal phase / Phase 8 / accept); later plans read an 'Inputs' note instead of having their PLAN.md edited"

key-files:
  created:
    - testdata/real/arctic-p12-default-r1.ndjson
    - testdata/real/arctic-p12-holdout-r1.ndjson
    - testdata/real/README.md
    - internal/cli/analyze_real_test.go
    - .planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md
  modified:
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md

key-decisions:
  - "Maintainer accepted every disposition of 07-FINDINGS.md on 2026-11-15 ('Accept'): fix-now F-01 (gap plan), F-02 (07-11), F-07 (07-09); decimal phase 7.1 for F-04 (F-05 folded in); Phase 8 for F-03, F-06, F-08, F-09; accept F-10"
  - "07-11 covers start.duty as well as stop.duty (the same scanFlat), so the F-02 fix stays in one place"
  - "rec_schema stays 1; plan timings unchanged in Phase 7; the 1 % stairs stay (no device ramp primitive); fixtures stay committed uncompressed"

requirements-completed: [MEAS-01]  # MEAS-03 was closed earlier; MEAS-06 is also declared by 07-09 and 07-12 (not done) and stays open

coverage:
  - id: D1
    description: "A real Arctic P12 Pro PST LN is recorded on the bench with the default and the holdout plans, unchanged, through the bare `run` at the S2 defaults; no holes"
    requirement: MEAS-06
    verification:
      - kind: other
        ref: "bin/sil fan-analyze run (default 24100 samples, holdout 22700 samples, exit 0, seq contiguous, 0 holes); sha256 in testdata/real/README.md"
        status: pass
    human_judgment: false
  - id: D2
    description: "fit, verify (in-sample and hold-out) and report read the real recordings with their documented exit codes and the full plan-named metric set"
    requirement: MEAS-03
    verification:
      - kind: integration
        ref: "TestRealRecordings (internal/cli/analyze_real_test.go): fit 0, verify 0 or 1 never 2, report self-contained, fitted max rpm in 1530..2070; real run: fit 0, verify 1 (tolerance_exceeded) twice, report 0, 35 and 32 metrics"
        status: pass
    human_judgment: false
  - id: D3
    description: "The fixtures hold no device address, key, MAC, SSID or PSK and equal what run wrote"
    requirement: MEAS-06
    verification:
      - kind: unit
        ref: "TestRealFixturesScrubbed (address, MAC, key, ssid/psk/password patterns, header fields, bench.env values when set, sha256 against the README)"
        status: pass
    human_judgment: false
  - id: D4
    description: "Every misfit has an id, evidence and a disposition; the maintainer confirmed them, the rec_schema, plan-timing and D-13 questions are decided, and the fix-now items are routed before the hardening builds on them"
    requirement: MEAS-01
    verification:
      - kind: other
        ref: "07-FINDINGS.md sections Misfits, rec_schema decision, Plan-timing decision, D-13 ramp follow-up, Maintainer decision, Inputs from 07-08 findings"
        status: pass
    human_judgment: true
    rationale: "The disposition of each misfit is the maintainer's judgement on real data; the reply 'Accept' is quoted verbatim in 07-FINDINGS.md"
---

# Phase 7 Plan 8: First real Arctic P12 recordings, findings and dispositions Summary

**The first two real recordings (ARCTIC P12 Pro PST LN on the Rev 4.0 B-sample, default and holdout plans, 0 holes at 50 ms x 10) go through run, fit, verify and report and are committed as scrubbed regression fixtures; both verdicts fail the provisional synthetic tolerance on the same four metrics, and 07-FINDINGS.md traces that to two rule defects (F-01, F-02), one preflight defect (F-07) and a model-form question (F-04), with all dispositions accepted by the maintainer.**

## Performance

- **Duration:** not timed end to end: two bench recordings of about 20 minutes each, the analysis and writing around them, and this final session (the maintainer decision, the follow-up records and the closing documents)
- **Tasks:** 3 (task 1 a tracer, task 2 auto, task 3 the decision checkpoint)
- **Commits:** 3 measured in `plan_head_before..HEAD` (before this summary's own commit)
- **Files:** 5 created (two fixtures, README, test, FINDINGS), 1 document modified, plus this summary

## Accomplishments

- **Task 1 (tracer):** the default plan recorded on the bench, then fit (exit 0), in-sample verify (exit 1, `tolerance_exceeded`), and the FINDINGS draft with the Delivered, Fan and first-segment sections.
- **Task 2:** the holdout recorded, hold-out verify (exit 1) and the report with `--holdout` (exit 0, verdict FAIL), the findings completed (misfits table, repeatability, verdicts, stop-duty data, rec_schema and plan-timing proposals, Phase 6 seed items, D-13), both recordings copied byte for byte to `testdata/real/` with the README, and `TestRealFixturesScrubbed` and `TestRealRecordings` in `make check`.
- **Task 3 (decision):** the maintainer replied "Accept". The decision, the resolved dispositions and an "Inputs from 07-08 findings" note for the 07-09 and 07-11 executors are in 07-FINDINGS.md; the F-01 gap plan and decimal phase 7.1 are recorded as follow-ups in `deferred-items.md` and STATE.md.

## What the first real session showed (07-FINDINGS.md has the detail)

| Topic | Result |
|-------|--------|
| Delivered | 50 ms x 10, spacing p99 27 us, 0 holes in 46,800 samples, device time / seq / cumulative count as designed; fixtures 1.31 and 1.24 MB |
| The fan | ACFAN00350A P12 Pro PST LN, not the plain P12 the shipped profile describes; slow, rate-limited acceleration (about 10 s to 90 %, 16 s to 100 %), start/stop hysteresis in 0 dB mode (stops in (0.0699, 0.0801], starts in (0.0801, 0.0899]) |
| Noise and repeatability | fit `noise_rpm` 12.4 (assumed 20); repeat-block rms 10-11 rpm, `t90` 0.2 s, pass-to-pass counts within 0.26 % |
| Fit | converged deterministically, no warning, no LM fallback needed; two thresholds written `unobservable` although the data bound them (F-02) |
| Verdicts | in-sample 5 of 35 fail, hold-out 4 of 32 fail; all 19 steady and all 5 `t90` metrics pass on unseen duties (F-10) |
| First-segment check | confirmed in a sharper form: 13 counts in the first rest (a 0.23 s delayed hard cut), which makes `start_duty` score 0.08 against 0.02 (F-01) |

## Dispositions (maintainer, 2026-11-15, "Accept")

| Disposition | Items | Route |
|-------------|-------|-------|
| fix-now | F-01 | gap plan, `/gsd-plan-phase 7 --gaps` (not created here) |
| fix-now | F-02 | 07-11, widened to `start.duty` as well as `stop.duty` |
| fix-now | F-07 | 07-09: poll until the preflight reading is settled, or settle of at least 20 s |
| decimal phase | F-04 (F-05 folded in) | proposed 7.1, model iteration (not created here) |
| Phase 8 | F-03, F-06, F-08, F-09 | fan file, min-step rule, step dwell, tolerance pre-registration |
| accept | F-05, F-10 | informational |

rec_schema stays 1, plan timings are unchanged in Phase 7, the 1 % stairs stay, the fixtures stay uncompressed.

## Task Commits

1. **Task 1** (tracer): `cc12c1a` first real recording through run, fit and verify, FINDINGS draft
2. **Task 2** (auto): `f518f67` real fixtures, the chain test on them and the completed 07-FINDINGS.md
3. **Task 3** (decision): `c0257c8` the maintainer decision, the inputs for 07-09 and 07-11, the follow-up records

## Deviations from Plan

None - plan executed as written. The fan on the bench turned out to be the P12 Pro PST LN, not the plain P12 the plan and `fans/arctic-p12-pwm-pst.toml` assume; that is a finding (F-03), not a deviation, and the plans were run unchanged (D-10). Per the task text, 07-09-PLAN.md and 07-11-PLAN.md were not edited; their fix-now items are carried by the "Inputs from 07-08 findings" note in 07-FINDINGS.md (the plan's Task 3 names no other mechanism).

## Requirements

- **MEAS-01 marked complete:** declared by 07-04, 07-06, 07-07 and 07-08, all of which now have a SUMMARY. The spike results are recorded and acted on. The one spike part without hardware evidence (S4a, 100 % on boot) is deferred by the maintainer and is carried by MEAS-02, which stays open.
- **MEAS-03:** already complete (closed earlier).
- **MEAS-06 stays open:** also declared by 07-09 and 07-12, neither done.

## Auth gates

None. The board was reached with the key from `bench.env` as in 07-06 and 07-07; no value of it, no address, MAC or SSID is in any committed file (pinned by `TestRealFixturesScrubbed`, and 07-FINDINGS.md was scanned before each commit).

## Known Stubs

None.

## Threat Flags

None beyond the plan's register. T (bench to public repo): the fixtures are scrubbed by construction (the header holds only tool, board id, port, sample_ms, date, esphome and the plan) and by test; they are byte-identical to what `run` wrote.

## Issues Encountered

- `make check` passed (exit 0, first run, `internal/cli` 237 s) on the final tree, with `TestRealFixturesScrubbed` and `TestRealRecordings` in it; `go.mod` and `go.sum` unchanged. None of the known engine or supervisor flakes in `deferred-items.md` triggered.
- The known flakes in `deferred-items.md` were not touched.

## Leftover state

The board is running the measuring firmware with no client attached (fail-safe: all fans at 100 %); the fan is on port 1. `bench.env` and `secrets.yaml` stay in place. `reports/07/` (git-ignored) holds every JSON result, the fitted file `arctic-fit.toml` (not promoted, F-02/F-03) and `report.html`. No flash or OTA was done in this plan.

## Self-Check

## Self-Check: PASSED

Found: `testdata/real/arctic-p12-default-r1.ndjson` and `-holdout-r1.ndjson` (sha256 as in the README), `testdata/real/README.md`, `internal/cli/analyze_real_test.go`, `07-FINDINGS.md` (Maintainer decision and Inputs sections), `deferred-items.md`; commits `cc12c1a`, `f518f67`, `c0257c8`.
