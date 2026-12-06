---
phase: quick-261206-wny
plan: 01
subsystem: analyze/fit
tags: [recovery, known-miss, classifier, review-fix]
requires: [07.1 review WR-02, WR-03]
provides: [direction-aware NaN-safe fit.ClassifyRecovery, fit.KnownMissSlack, hold-fan taus on the shared classifier]
affects: [internal/analyze/fit, e2e host leg guard]
key-files:
  modified:
    - internal/analyze/fit/bands.go
    - internal/analyze/fit/recovery_test.go
    - internal/analyze/fit/identify_test.go
    - e2e/meter_recovery_known_test.go
    - e2e/meter_recovery_test.go
    - analyze/README.md
    - .planning/phases/07.1-model-iteration-and-host-leg-follow-ups/07.1-REVIEW-DISPOSITION.md
    - .planning/todos/completed/2026-12-06-tighten-carried-known-misses.md
decisions:
  - "KnownMissSlack = 0.1 of the row band, exported, not a recovery band (P-09 untouched)"
  - "A better-but-still-out hold value (tau_up 1.16 on seed 21) is now known, following the shared no-worse-than-recorded contract instead of the old exact four-digit match"
metrics:
  tasks: 3
  commits: 3
  plan_head_before: 5d3f9ab92eb2fc157f1438f036485ea96cfa8f8d
  plan_head_after: edcc1c24159f7870be91ebd99484656d544b2991
actuals:
  tasks: 3
  commits: 3
commits: 3
plan_head_before: 5d3f9ab92eb2fc157f1438f036485ea96cfa8f8d
plan_head_after: edcc1c24159f7870be91ebd99484656d544b2991
completed: 2026-12-06
status: complete
---

# Quick 261206-wny: WR-02 and WR-03 of the 07.1 review Summary

Carried known misses now cover exactly the named miss: `fit.ClassifyRecovery` is direction-aware (same side of the truth, no further out than the recorded value plus a tenth of the band), NaN-safe and rejects an empty WhyPrefix, and the Noctua seed-21 `tau_up` carry runs through the same classifier with a kind that comes from the fit.

## Commits

| Task | Commit | Message |
| ---- | ------ | ------- |
| 1 (WR-02) | 1730aff | fix(quick-261206-wny): direction-aware, NaN-safe carried-miss window in fit.ClassifyRecovery |
| 2 (WR-03) | 4679db7 | fix(quick-261206-wny): hold-fan taus through fit.ClassifyRecovery with a fit-derived kind |
| 3 (docs) | edcc1c2 | docs(quick-261206-wny): carried-miss rule in README, WR-02/WR-03 fixed, todo completed |

## What changed

- `bands.go`: exported `KnownMissSlack = 0.1`; `ClassifyRecovery` rewritten. A row is judged only if Truth and Fitted are both finite (valued) or both NaN (value-less); anything else is unexpected, never known or cleared. A known miss must have the entry's WhyPrefix, then its signed error must lie in [min(0,recorded) - slack, max(0,recorded) + slack] (written as a positive inside test so NaN falls out). The message names `got worse` or `changed side of the truth`. Entry and row must agree on having a value. An entry with an empty WhyPrefix is reported as unexpected and carries nothing. `RecoveryRows` tau Why now starts `more than 15 % from the truth: 17.8 %` (no code or test read the old text).
- `recovery_test.go`: `TestClassifyRecovery` extended (wrong side, beyond slack, NaN, value-less rows, empty WhyPrefix, fixed "gets worse" edges). `holdVerdict` removed; `holdRows` and `holdClassify` route the hold taus through `ClassifyRecovery`; `checkHoldTaus` takes `res Result`; `TestHoldKnownCarriesOnlyItsMiss` rewritten with a kind-mismatch case. `identify_test.go` caller updated.
- `e2e/meter_recovery_known_test.go`: slack-edge and mirror (13.3) cases; `meter_recovery_test.go`: doc comment only.
- `analyze/README.md`, `07.1-REVIEW-DISPOSITION.md` (WR-02, WR-03 = `fixed: quick 261206-wny`), todo moved to `.planning/todos/completed/`.

## RED runs

- Task 1: the new `TestClassifyRecovery` subtests were run against the old classifier (only the `KnownMissSlack` constant added so the tests compile) and failed in six subtests: coast_tau 1.7 accepted, mirror 9.47 accepted, noise 27.4 accepted, NaN fitted on a missed row known, finite entry on a value-less row known, empty WhyPrefix entry carried a miss. All pass on the new classifier.
- Task 2: the old `holdVerdict` was deleted by the task, so the old code cannot run the new test. RED was shown by temporarily disabling the provenance override in `holdRows` (restored before commit): "another kind at the carried value" read as known and "another kind within band" read as cleared, which is exactly what the old tautological check let through.

## Deliberate behaviour change

A better-but-still-out-of-band hold value on seed 21 (tau_up 1.16) is now known; the old check required the recorded value to four digits. This follows the shared "no worse than recorded, same side" contract. It is covered by a test case and does not turn any seed red.

## Verification

- `GOFLAGS=-p=1 make check`: real run, exit 0 (fmt-check, vet incl. `-tags sil_e2e`, `go test -race ./...`, test-cpp). `internal/analyze/fit` ok in 484 s, `internal/cli` ok in 286 s. `internal/cli` `TestFanAnalyzeRunAbort/interrupted` did not flake, so no rerun was needed.
- Seed 21 logs exactly two known tau_up lines (`TestRecoveryHoldFan` and `TestFitHoldFan`); `SIL_ANALYZE_SEEDS=12 go test -run TestRecoveryHoldFan` green; `go test -tags sil_e2e -run '^TestMeterRecoveryKnownMisses$' ./e2e/` green.
- P-09 diff gates against 5d3f9ab: no band constant, `bandEps` or seed/`fitSeed`/`meterRecoverySeed` line changed.
- NOT run: the opt-in long host leg `make e2e-meter-recovery` (about 25 min real time). Its `tach.noise_rpm` carry now holds only for a fitted value in (26, 27.3]; the next host run will decide whether that window is enough for the recording's jitter.

## Deviations from Plan

None. The plan was executed as written. (A linter or user edit touched the `changed kind` message in `e2e/meter_recovery_known_test.go` between my edits; the file was consistent and passing, so it was kept.)

## Known Stubs

None.

## Self-Check: PASSED

Commits 1730aff, 4679db7, edcc1c2 exist on claude/main; the todo is in `.planning/todos/completed/` and not in `pending/`.
