---
phase: 07-measuring-firmware-and-board-link
reviewed: 2026-12-05T00:00:00Z
depth: standard
files_reviewed: 16
files_reviewed_list:
  - Makefile
  - analyze/README.md
  - e2e/meter_recovery_diag_test.go
  - e2e/meter_recovery_known_test.go
  - e2e/meter_recovery_test.go
  - e2e/meter_test.go
  - internal/analyze/compare/metrics.go
  - internal/analyze/compare/startduty_test.go
  - internal/analyze/compare/t90skip_test.go
  - internal/analyze/fit/recovery_test.go
  - internal/analyze/measure/gaps.go
  - internal/analyze/measure/gaps_test.go
  - internal/analyze/report/testdata/report.golden.html
  - internal/cli/analyze_real_test.go
  - internal/cli/analyze_run_test.go
  - internal/cli/analyze_verify_test.go
findings:
  critical: 0
  warning: 2
  info: 4
  total: 6
status: issues_found
---

# Phase 7: Code Review Report (incremental since 3605811)

**Reviewed:** 2026-12-05
**Depth:** standard
**Files Reviewed:** 16
**Status:** issues_found

This is an incremental review of `git diff 3605811..HEAD` for the listed files. The previous report is in git history.

## Summary

The production changes are small: `measure/gaps.go` (`EntryDuty`, segment 0 judged as a step from 100 %), `compare/metrics.go` (`startDuty` reads the tail window of the span before the first ramp_up; t90 steps under `min_step_rpm` are listed in `skipped`). The rest is test, harness and doc work. I read all of it against the surrounding code.

Checks run:
- `go vet -tags sil_e2e ./e2e/` is clean.
- `go test` on `compare`, `measure` and `report` passes.
- I re-ran `TestRecoveryBandsHostConditions` with `SIL_HOST_TWIN=1`. It reproduces the logged state: `stop.duty` is the only miss, with provenance "unobservable" and a gap of 17.5 against the limit of 20.
- I did not run the e2e tests (`TestMeterFanGuard`, `TestMeterRecovery`). They need the ESPHome build and, for the recovery test, about 25 minutes.

I found no correctness or security defects in the production code. The two warnings concern tests that can no longer fail or can no longer detect a change.

## Warnings

### WR-01: `TestRecoveryBandsHostConditions` can never fail, and its skip reason is stale

**File:** `internal/analyze/fit/recovery_test.go:380-384, 413-415, 480-485`
**Issue:**
- `hostLegOpen` is a non-empty constant, so the test always ends in `t.Skipf`. This holds even with `SIL_HOST_TWIN=1`: the re-run I did above ends in `--- SKIP`, not FAIL. The `for _, m := range misses` loop that would call `t.Errorf` is guarded by `if hostLegOpen != "" { continue }`, so it is dead code while the constant is set.
- The twin is therefore not a regression signal. If the twin got worse (a second miss, or a row in a different place), nothing would flag it.
- The skip text still says "branch C or D decided at the 07-15 Task 2 checkpoint". Since 07-16 the root cause of the original misses is known (the v0.1.0 fixture). The live item is the `stop.duty` provenance, which is owned by Phase 7.1. The constant describes a state that no longer exists.
- The constant-controlled branches (`hostLegOpen != ""`) are also a compile-time-constant condition. `go vet` and staticcheck are not troubled by this, but it reads as dead code.

**Fix:** Replace the all-or-nothing skip with a known-miss allowlist, the same mechanism as `knownRecoveryMisses` in `e2e`. For example:
```go
var twinKnown = map[string]bool{"stop.duty": true} // Phase 7.1, replay entry (F-01)
...
for _, m := range misses {
    if twinKnown[m.Path] { t.Logf("known (Phase 7.1): %s ...", m.Path); continue }
    t.Errorf(...)
}
```
Then drop `hostLegOpen` and the env switch, and update the text to name the real owner. Note that the variants cost about 3 minutes under `-race`, so run them only when a miss needs diagnosing. The full-conditions fit alone is about 10 s.

### WR-02: A known miss is matched by path only, so a changed cause on `stop.duty` stays "known"

**File:** `e2e/meter_recovery_test.go:204-225` (`classifyRecovery`), `e2e/meter_recovery_test.go:187-189` (list)
**Issue:** The one carried entry is `stop.duty`, a provenance miss: the value is right (fitted 0.05, truth 0.05), but the row says `unobservable` where the test wants `measured`. `classifyRecovery` decides "got worse" only by `|fitted - truth| > |recorded - truth| + band`. For this entry that is `|fitted - 0.05| > 0.01`, which is the band itself. So:
- Any later miss of `stop.duty` whose value is within 0.01 and whose cause is something else is logged as "known (gap item)" and never fails. Examples are a different provenance or a different `Why`.
- A real regression in the stop-duty estimate that stays under 0.01 off, with `unobservable` unchanged, is indistinguishable from the recorded state.

The test reports an unchanged provenance miss and a miss with another cause the same way. The README describes the known item as a provenance miss specifically.

**Fix:** Let `knownMiss` carry the miss kind (for example the provenance string, or a substring of `Why`) and treat a mismatch as unexpected:
```go
type knownMiss struct { Path string; Fitted float64; Provenance string }
...
if r.Provenance != k.Provenance { unexpected = append(unexpected, line+" (known miss changed kind)"); continue }
```
This needs `fit.Row` to expose the provenance. If it does not, match on a stable prefix of `Why`.

## Info

### IN-01: `meterRecovery` known-miss tests use hand-typed rows

**File:** `e2e/meter_recovery_known_test.go:62-77`
**Issue:** The subtest "carried list of 07-18" builds four `fit.Row` values by hand and asserts the classification. It only checks `classifyRecovery` against numbers typed from `07-FINDINGS.md`. It cannot notice that the real host leg now behaves differently. The comment says so ("The leg is not run again for this"), so this is an accepted limit. The README sentence "31 of 32 rows within band" rests on one run and is not checked anywhere.
**Fix:** None required. Re-run `make e2e-meter-recovery` at the next opportunity and drop the synthetic subtest if the row table can be asserted from the real run.

### IN-02: Stale value comment on `knownMiss.Fitted`

**File:** `e2e/meter_recovery_test.go:~160`
**Issue:** The field comment still says "what the recorded run (Arctic, seed 21, 1231 s) fitted". The recorded run is now the 07-16 run, and the only entry (`stop.duty`, 0.05) is the base's own value, not a fit result of that run (the row's provenance is `unobservable`). The comment misdescribes it.
**Fix:** Say "the value the recorded run wrote for this path (07-16)".

### IN-03: Diagnostic file repeats the Arctic path and can panic on an empty recording

**File:** `e2e/meter_recovery_diag_test.go:~60, ~110, diagTable (a) and (g)`
**Issue:**
- `diagTruth` and `TestMeterCountPathProbe` build `fans/arctic-p12-pwm-pst.toml` inline. This is the path `meterFanFile(t)` now defines in `meter_test.go`. The probe's `--base` is hard-coded to the Arctic, while the truth can be changed by `SIL_E2E_DIAG_FAN`, so the two can disagree silently.
- `diagTable` indexes `meas.T[0]` and `meas.T[len(meas.T)-1]` without checking for an empty recording. A recording with no samples would panic.
- In row (e), `(c.T-origin)%100_000` is negative if a command precedes `origin`.

These are opt-in diagnostics that judge nothing, so the impact is small.
**Fix:** Use `meterFanFile(t)` as the default of `diagTruth` and for `--base` (or pass the same file to both). Add `if len(meas.T) == 0 { t.Fatalf(...) }` at the top of `diagTable`.

### IN-04: `EntryDuty` assumes every recording passed the preflight

**File:** `internal/analyze/measure/gaps.go:32-36, 125-133`
**Issue:** The rule "segment 0 is a step from 1.0" is true for a board run through `fan-analyze run` (preflight hold, or the fail-safe of an idle board). `CheckGaps` is a plain function of a recording, and if a recording from another source (or a replayed file) did not enter from 100 %, a hole in its first 2 s would be refused as a transient of a step that did not happen. It also means a plan whose first segment is within 0.05 of full duty is exempt. This is consistent with the doc comment and tested, so it is a documented trade-off and not a defect. `startDuty` has the matching assumption in its tail-window rule: a fan with coast time constants long enough to still turn in the last 5 s of the first 20 s rest would be read as "running" (a start not from rest). That is correct semantics, but nothing tests a slow-coast fan.
**Fix:** None required. If other board sources appear, make the entry duty a recording-header field instead of a package constant.

---

_Reviewed: 2026-12-05_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard (incremental since 3605811)_
