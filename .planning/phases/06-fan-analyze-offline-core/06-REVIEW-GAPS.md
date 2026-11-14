---
phase: 06-fan-analyze-offline-core
scope: gap closure 06-09..06-12 (git diff 9df2902 HEAD -- . ':!.planning')
reviewed: 2026-11-13T23:05:23Z
depth: deep
files_reviewed: 22
files_reviewed_list:
  - README.md
  - internal/analyze/compare/compare.go
  - internal/analyze/compare/compare_test.go
  - internal/analyze/compare/metrics.go
  - internal/analyze/compare/tolerance.go
  - internal/analyze/compare/tolerance_test.go
  - internal/analyze/fit/fit.go
  - internal/analyze/fit/recovery_test.go
  - internal/analyze/recording/recording.go
  - internal/analyze/recording/recording_test.go
  - internal/analyze/report/report.go
  - internal/analyze/report/report_test.go
  - internal/analyze/report/testdata/report.golden.html
  - internal/apperr/codes.go
  - internal/cli/analyze.go
  - internal/cli/analyze_fit.go
  - internal/cli/analyze_outpath_test.go
  - internal/cli/analyze_record_test.go
  - internal/cli/analyze_report.go
  - internal/cli/analyze_report_test.go
  - internal/cli/analyze_verify_test.go
  - internal/cli/libguard.go
findings:
  critical: 0
  warning: 3
  info: 4
  total: 7
status: issues_found
disposition: all 7 deferred to Phase 7 (maintainer decision 2026-11-14)
---

# Phase 6 Gap Closure (06-09..06-12): Code Review Report

**Reviewed:** 2026-11-13
**Depth:** deep (diff read in full, callers traced, behaviour checked by running code)
**Files Reviewed:** 22
**Status:** issues_found

This report covers only the source changes of plans 06-09 to 06-12. The rest of the phase is in
`06-REVIEW.md`; nothing there was re-reviewed. Finding IDs carry the prefix `G-`.

## Summary

No critical finding: I found no panic, no data-loss path and no wrong exit class in the changed code.
Three warnings, all reproduced by running code, and four info items.

The largest one is in 06-10. The whole-recording stop-duty profile decides `measured` against
`unobservable` from the difference of two objective values, and neither value is at its minimum. The error
of the optimiser is larger than the 20 noise variances the rule decides on in 14 of the 40 synthetic fits.
The second warning is that no test fails when the "flat" half of that rule is removed. The third is an
interaction of the 06-09 cmd-duty tolerance with consumers that compare the cmd duty exactly.

What was run, all in a scratch copy of `HEAD` outside the repository (the repository is untouched):

- `go vet` and `gofmt -l` on the changed packages: clean.
- `go test -count=1` on `internal/cli`, `internal/apperr`, `internal/analyze/{recording,compare,report}`: pass.
- `SIL_ANALYZE_SEEDS=20 go test -run '^TestRecoveryThresholds$' ./internal/analyze/fit/`: 40 of 40 pass, and
  the logged gaps match the 06-10 SUMMARY (Arctic seed 21 at 23.3, seed 28 at -4.2, seed 33 at 109.5).
- A 60 s fuzz of `recording.Read` plus `Spans`, `Script`, `End`, `Origin` seeded with the kind-less first
  lines (5.2 million executions): no panic. The CR-01 fix holds.
- The built binary against the out-is-input guard: same path, another spelling, a path through a
  symlinked directory, `--out rec.ndjson/`, report with `--out` equal to the fan. Each was refused or failed
  cleanly, input checksums unchanged, no `.sil-write-*` file left.
- An instrumented copy of `fit.go` for G-WR-01, a mutation of `scanFlat` for G-WR-02, a mutation of
  `LoadTolerance` for G-IN-02, and edited recordings through `sil fan-analyze verify` for G-WR-03.

Checked and found sound: the nil check in `addHeader` and the order of the `addCmd` checks; the sentinel
mapping in `VerifyCmd.Run` and `ReportCmd.Run` (only the hold-out reaches `compare.Verify`, so naming
`c.Holdout` is right); `input_write_refused` is registered as exit 1 and `TestRegistryMatchesCallSites`
passes; `checkOutNotInput` runs before any read in all three verbs and after the seed check in `simulate`;
`start_latency` is scored with k 0 and repeatability 0 and the golden changed in one cell. No wall clock,
no new dependency, stdlib `testing` only.

## Warnings

### G-WR-01: The whole-recording stop gap is dominated by optimiser error, not by the recording

**File:** `internal/analyze/fit/fit.go:514` (the neighbour's simplex run), `:520` (the chosen duty's value),
`:533-548` (`scanFlat`)
**Reproduced:** yes, by running an instrumented scratch copy on the 40 fits of `TestRecoveryThresholds`.

**Issue:** `stopProfileWhole` returns `SecondV - BestV`, and `scanFlat` calls the stop duty flat when that
is below `FlatDelta` (20) noise variances. Both terms are meant to be profile minima. Neither is.

1. *The neighbour.* Line 514 runs one Nelder-Mead from the stage-6 optimum with a first simplex of
   `refineScale` (0.15). The objective is a sum of squared whole-pulse differences, so it is piecewise
   constant, and the small simplex stalls on a plateau: every run ended after 13 to 96 of its 200
   evaluations (53 to 88 on the Arctic). Tightening the tolerance to `simplexTol` with a budget of 1000
   changed nothing on any Arctic fit, so neither `profileTol` nor `profileEvals` is the limit. Starting the
   same two-parameter profile from the same point with the code's own `firstScale` (0.5) finds a lower
   objective for the best neighbour by more than 1 noise variance in 20 of 40 fits and by 20 or more in 14
   of 40 (7 of the 20 Arctic fits). The wider simplex is sometimes worse too (Arctic seed 32, duty 0.04:
   1155 against 1187), so one run of either size is not a profile value; the minimum over several is.
2. *The chosen duty.* Line 520 scores it at `bestX` without any refit. The same wider simplex lowers it by
   up to 107 noise variances (Arctic seed 38) and by 91 on Arctic seed 21.

A too-high neighbour overstates the gap, which is the direction D-10 forbids (a flat value written
`measured`). A too-high chosen value understates it. Measured numbers (objective in count^2, gap in noise
variances):

| Arctic seed | chosen | neighbour, code | same profile, first simplex 0.5 | gap, code | gap, neighbour re-optimised |
|---|---|---|---|---|---|
| 28 | 0.06: 1143 | 0.05: 1141 | 0.05: 1128 | -4.2 | -31.4 |
| 32 | 0.05: 1092 | 0.06: 1157 | 0.06: 1113 | 136.2 | 45.4 |
| 39 | 0.05: 1112 | 0.06: 1164 | 0.06: 1128 | 109.1 | 33.6 |
| 25 | 0.05: 1059 | 0.04: 1128 | 0.04: 1096 | 151.8 | 81.4 |
| 21 | 0.05: 1105 (1062 when re-optimised) | 0.06: 1116 | 0.06: 1116 (no gain) | 23.3 | 23.3 (114.6 with the chosen re-optimised too) |

Three consequences:

- **Arctic seed 28 is not a tie.** The reason the fit prints is "the recording cannot separate stop duty
  0.06 from 0.05 ...: the objective differs by -4.17 noise variances". With the neighbour at its minimum the
  true duty 0.05 is ahead by 31 noise variances (67 with all four dynamics free). The whole recording does
  separate the two; stage 6 picked the wrong one. The checkpoint decision in 06-10 ("honestly
  unobservable") was taken on the -4.17 figure. The 06-10 SUMMARY already suspected this failure for the
  planning-time 43.9 ("the competitor ... was probably under-optimised"); the shipped code has the same
  weakness in the other direction.
- **The recorded margins are not properties of the recordings.** The "thin" Arctic seed 21 margin of 23.3
  in `deferred-items.md` is 114.6 once the chosen duty is optimised like its neighbour, and the "Arctic
  range 60 to 155" contains seeds whose gap is 33.6 and 45.4.
- **No verdict flips on these 40 synthetic fits under the code's own two-parameter profile.** That is the
  honest limit of this finding. With all four dynamics free on both sides (the chosen duty had all four
  fitted, the neighbour only two), Arctic seed 36 comes out at 19.2 and seed 35 at -21.5, both flat, where
  the code writes `measured` at 68.2 and 77.4. That comparison is itself start-dependent, so I report it as
  a sign of how unstable the number is, not as the true gap.

This is not a request to tune `FlatDelta`, a band or a seed (D-34). The threshold is fine; the two numbers
compared against it are not what the doc comment of `stopProfileWhole` says they are. On a real recording
in Phase 7 the same code decides the provenance of `stop.duty`.

**Fix:** Give the chosen duty and each neighbour the same optimiser and take the minimum over more than one
start, so both terms are profile values:

```go
// profile is the lowest whole-recording objective for stop duty c.stop over tau_down and coast_tau.
profile := func(c working, starts ...[]float64) float64 {
	full := pr.dynamics(c, from, to)
	two := func(y []float64) float64 { return full([]float64{x[0], y[0], y[1], x[3]}) }
	best := math.Inf(1)
	for _, st := range starts {
		for _, scale := range []float64{refineScale, firstScale} {
			if _, f, _ := NelderMead(two, []float64{st[1], st[2]}, scale, profileEvals, simplexTol); f < best {
				best = f
			}
		}
	}
	return best
}
// neighbour:  vals[i] = profile(c, start, x)
// chosen:     sc.BestV = math.Min(pr.dynamics(w, from, to)(x), profile(w, x))
```

Then re-run the 40 fits and record the new gaps, and re-take the seed 28 decision on the corrected number.
See G-IN-01 for the case where the neighbour wins clearly.

### G-WR-02: No test fails when the "flat" half of the whole-recording rule is removed

**File:** `internal/analyze/fit/recovery_test.go:173-209` (`TestRecoveryThresholds`), `:182` (the only use
of `stopGap`), `internal/analyze/fit/fit.go:70-74` (`Result.stopGap`)
**Reproduced:** yes, by mutation.

**Issue:** I added `if whole { return id }` as the first statement of `scanFlat`, so the whole-recording
profile can never call the stop duty flat. Result:

- `go test ./internal/analyze/... ./internal/cli/` at the default seeds: all pass.
- `SIL_ANALYZE_SEEDS=20 ... -run '^TestRecoveryThresholds$'`: pass.
- `SIL_ANALYZE_SEEDS=20 ... -run '^TestRecoveryBands$'`: only the two accepted fan2 curve misses (W2) fail.
  Arctic seed 28 now passes, so removing the honesty rule makes the suite greener.

The reasons, by reading:

- `TestRecoveryThresholds` accepts both outcomes for `stop.duty` (`mayBeFlat`). Its unobservable branch
  only checks for a non-empty reason, which every path that marks a value sets.
- `checkFlatNotMeasured` cannot fail by construction: `Run` copies every flat entry into `unobs` before the
  last `assemble`, so a flat path is never in `res.Measured`. It checks `assemble`, not the flatness
  decision. The doc comment's claim that the test "gates ... a threshold that is falsely measured" does
  not hold.
- `Result.stopGap` exists "for tests" and is only passed to `t.Logf`. No assertion reads it, so it is a
  test hook in a production struct with no test behind it.
- At the default two seeds the test asserts nothing that `TestRecoveryBands` does not already assert on the
  same cached fits.

`TestStopDutyMeasuredWhenProfileTies` does pin the other half (seed 33 must be measured), so a rule that
is always flat would be caught.

**Fix:** A deterministic unit test of `scanFlat` with `whole = true` needs no fit: a gap just under
`FlatDelta*sigma2` is flat with the whole-recording wording, a gap equal to it is not, a negative gap is
flat, `SecondV = +Inf` leaves the entry alone. In `TestRecoveryThresholds`, assert on the number instead of
logging it:

```go
// a gap below FlatDelta must never be written measured (the other direction is not asserted: a stop duty
// can be unobservable for another reason, for example the probe)
if g := f.res.stopGap; !math.IsNaN(g) && g < FlatDelta && provKind(p, "stop.duty") == model.KindMeasured {
	t.Errorf("%s: stop.duty is measured with a whole-recording gap of %.1f (< %d)", who, g, FlatDelta)
}
```

Either that, or drop `stopGap` from `Result`.

### G-WR-03: The reader now accepts a cmd duty within 0.005 of the plan, but the consumers compare the cmd duty exactly

**File:** `internal/analyze/recording/recording.go:397` and `:414` (the rule), `:545` (`Span.Duty` is the cmd
duty), `internal/analyze/compare/metrics.go:116`, `:152`, `:239`
**Reproduced:** yes, with edited recordings through `sil fan-analyze verify`.

**Issue:** 06-09 declares a cmd duty valid when it is within `cmdDutyTol` of its plan segment, and the
comment gives the reason: "the 1/1024 quantisation of a 10-bit PWM that a real board may report". The role
of a span comes from the plan, but `Span.Duty` is still the cmd duty, and `compare` uses it with exact
equality and as a name:

- `metrics.go:116` scores `start_latency` only when the previous span has `Duty == 0`. I took a hold-out
  recording of the Arctic (seed 121) and changed the cmd of the rest before the start segment from `0` to
  `0.004`. The reader accepts it. `verify` then returns 35 metrics instead of 36, `start_latency` is in
  neither `metrics` nor `skipped`, exit 0. The README promises that a metric that cannot be computed is
  "never left out silently". Against a fan with `start.delay_s` raised by 1 s the unedited recording fails
  on `start_latency` and `rms_windowed`, the edited one on `rms_windowed` only.
- `metrics.go:152` and `:239` build metric names from the cmd duty. With the cmd of the 0.35 sweep dwell
  set to its 10-bit value the metric is named `steady_up_0.34995112414467255`. Anything that keys on metric
  names sees a different verdict shape per board.

By reading only (not run): `fit` compares ramp duties with `threshold + rampStep - 1e-9`
(`curves.go` `withTails`), which also assumes duties on the plan's 0.01 grid.

The trigger for the first case is narrow (a board that reports a non-zero duty for a rest); the second is
exactly the case the tolerance was sized for. Before 06-09 any cmd duty was accepted, so this is not a
regression. It is the first time the code states that such a file is valid, without the consumers being
ready for it.

**Fix:** Decide what `Span.Duty` means. Either carry both:

```go
out[i] = Span{Seg: c.Seg, Role: seg.Role, Duty: seg.Duty, CmdDuty: c.Duty, Group: seg.Group, From: c.T, To: to}
```

with names, grids and the from-rest test on the plan duty and the replay on the cmd duty (`Script` already
uses `Cmd.Duty`), or keep one field and make `metrics.go:116` test the role
(`s.spans[i-1].Role == recording.RoleRest`) and name metrics from the plan segment. If neither is wanted
before Phase 7 defines what a board reports, set the tolerance to the float tolerance alone (1e-9): the
only writer today is the FakeBoard, which writes the plan duty exactly.

## Info

### G-IN-01: A neighbour that is clearly better is reported as "cannot separate ... (< 20)"

**File:** `internal/analyze/fit/fit.go:533-548`
**Reproduced:** partly (the numbers of G-WR-01 for Arctic seed 28); the wording by reading.
**Issue:** `scanFlat` treats every gap below `FlatDelta`, including a large negative one, as "the recording
cannot separate" the two duties. A gap of -31 means the opposite: the whole recording prefers the
neighbour, and stage 6 chose wrongly. The file then gets the base or template stand-in, which is the
neighbour only by coincidence (the template's 0.05 happens to be the Arctic's true stop duty). For a fan
whose stop duty is elsewhere, a clearly preferred neighbour would be replaced by 0.05.
**Fix:** When `SecondV - BestV <= -FlatDelta*sigma2`, move the stop duty to the neighbour and refit (as
`profileStop` does on a move), or at least say so in the reason ("the whole recording prefers X"). Keep
"cannot separate" for `|gap| < FlatDelta`.

### G-IN-02: Two `start_latency.k` rows of TestLoadTolerance pass without the fix

**File:** `internal/analyze/compare/tolerance_test.go:128-130`
**Reproduced:** yes, by mutation: with the new `case` in `LoadTolerance` removed, the rows for 0.001, 3 and
100 fail, the rows for 101 and -1 still pass.
**Issue:** Those two rows only ask for the text `start_latency.k`, which the generic range message
("start_latency.k = 101 is outside 0 to 100") also contains.
**Fix:** Assert `floor_s` (or "is not allowed") for all five values.

### G-IN-03: `report` maps internal render failures to `invalid_argument` naming the fan

**File:** `internal/cli/analyze_report.go:73-79`
**Reproduced:** no, read only.
**Issue:** 06-11 gave `VerifyCmd.Run` a `default` branch that maps an unknown error to `internal` (exit 2).
The sibling in `ReportCmd.Run` still sends everything that is not `ErrNothingToScore` to
`invalid_argument` with detail `fan`, and the new doc comment states that as the rule.
`RenderWithVerdict` also returns "report: plot data", "report: template" and "report: render" errors,
which are failures of the embedded assets, not of the fan file.
**Fix:** Map `compare.ErrNoTach` to `invalid_argument`/`fan` and everything else to
`apperr.Infra("internal", ...)`, as verify does.

### G-IN-04: `simulate` names an unknown plan name as "the plan file this command reads"

**File:** `internal/cli/analyze.go:51-54`
**Reproduced:** yes: `simulate fan.toml --seed 1 --plan foo --out foo` with a file `foo` present prints
`input_write_refused`, role `plan`.
**Issue:** The condition treats every `--plan` value other than `default` and `holdout` as a file.
`measure.ResolvePlan` only reads a value that ends in `.toml` or holds a path separator; `foo` is
`plan_invalid` ("unknown plan") and is never read. No harm (the refusal is safe), but the message is wrong
and the error code differs from the one the same command gives without `--out foo`.
**Fix:** Use the predicate of `ResolvePlan`
(`strings.HasSuffix(c.Plan, ".toml") || strings.ContainsRune(c.Plan, filepath.Separator)`), ideally through
one exported helper in `measure` so the two cannot drift.

## Disposition

Recorded 2026-11-14 by maintainer decision: no further gap pass in Phase 6 (D-34). All seven findings are
deferred to Phase 7. `06-REVIEW-DISPOSITION.md` covers `06-REVIEW.md` only and is not changed.

| Finding | Severity | Disposition | Where it is picked up |
|---------|----------|-------------|-----------------------|
| G-WR-01 | warning | deferred | Phase 7, with the first real recording: the stop-duty detection is proven again on real data; compare the two stop candidates at their own minima |
| G-WR-02 | warning | deferred | Phase 7, together with G-WR-01: a test that fails when the "flat" half of the rule is removed |
| G-WR-03 | warning | deferred | Phase 7, before the first real recording is verified: a real board reports quantised duty; role and metric names come from the plan segment, not from the cmd duty |
| G-IN-01 | info | deferred | Phase 7, together with G-WR-01 (a clearly better neighbour is not "cannot separate") |
| G-IN-02 | info | deferred | Phase 7 or before milestone close |
| G-IN-03 | info | deferred | Phase 7 or before milestone close |
| G-IN-04 | info | deferred | Phase 7 or before milestone close |

---

_Reviewed: 2026-11-13_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: deep_
_Scope: 06-09..06-12 gap closure only_
