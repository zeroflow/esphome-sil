# Deferred items (Phase 06)

Out-of-scope discoveries, not fixed by the plan that found them.

## Found during 06-05

- `internal/engine` `TestEngineSnapshotCarriesCurrentRPM` failed once under the full parallel `make check` ("after the replacement bus_connected true synced false, want true and true", engine_test.go:650); it passed on 5 reruns alone with `-race` and on the next full engine run. Timing-sensitive under CPU load; no engine file was touched by 06-05.
- `internal/web` test binary hung once (until killed, past 3 minutes) inside the full parallel `make check`; `go test -race ./internal/web/` alone passes in 6.4 s. No web file was touched by 06-05.

## Found during 06-06

- `TestRecoveryBands/fan2/seed26` fails at `SIL_ANALYZE_SEEDS=8`: `curve.up` at duty 0.20 is 549 rpm against a true 583 (34 rpm, strict band 30; one 5 s dwell tail, ~2.8 sigma). Maintainer accepted it as a known flake on 2026-11-13; 06-08 (20-seed calibration) should resolve it: longer low dwell or tail, or a sigma-based band for the lowest curve points.
- `internal/engine` `TestEngineReplugSwapsFanAndResetsToRest` hit a truncated bus frame once under load in full `make test`; passes alone. Same timing-sensitive family as the 06-05 entries.

## Found during 06-08

- `SIL_ANALYZE_SEEDS=20 go test -run '^TestRecoveryBands$' ./internal/analyze/fit/` (seeds 21..40, 40 fits): 3 fits fail, 37 pass. (a) `fan2/seed26` curve.up at duty 0.20, 549 rpm vs 583 (-34, strict band 30), the known 06-06 flake; (b) `fan2/seed34` curve.down at duty 0.15, 368 vs 400 (-32, band 30); (c) `arctic/seed33` stop.duty is written `unobservable` ("the ramp cannot separate duty 0.05 from 0.06: the fit objective differs by 0 noise variances (< 20)") although the default plan observes it on the other 39 fits; the copied base value is the true 0.05, so verify is unaffected. Not fixed: (a) and (b) are 2 misses of 440 fan2 curve points (0 of 520 Arctic points), both at the lowest strict-band sweep point of a curve, 32 to 34 rpm against 30; widening the maintainer's D-29 bands or lengthening a default-plan dwell is a design choice that also moves pinned artifacts (tracerLines 12153, the report golden). (c) is in 06-06's `fit.Identify` flatness rule and needs its own look.
- Margins that are thin and unchanged by the 06-08 tuning: the mutant `tau_up x2` of the fitted Arctic is caught by `rms_windowed` at only 1.01x to 1.07x of its limit (and 1.20x on the noise-0 Arctic); `up and down curves swapped` on the fitted Arctic at 1.10x to 1.19x. Raising the rms floor or k would let them pass, so the rms numbers are not to be loosened.

## Gap closure (06-09..06-12)

Recorded by 06-12. Per D-34 (scope correction, 2026-11-13) these synthetic seed and margin items are not Phase 6 work any more; they are revisited on real data in Phase 7.

- **W2, fan2 curve-point misses (maintainer-accepted 2026-11-13, unchanged).** `fan2/seed26` curve.up at duty 0.20 (549 rpm against a true 583.3, -34 rpm) and `fan2/seed34` curve.down at duty 0.15 (368 against 400, -32 rpm), against the 30 rpm strict band, at `SIL_ANALYZE_SEEDS=20` in `TestRecoveryBands`. Unchanged because no fitted value moved in 06-10: the failure set is the same two fits before and after. Bands and plans were not touched.
- **W3, thin mutant margins (accepted; rms floor and k not loosened).** The `tau_up x2` mutant of the fitted Arctic is caught by `rms_windowed` at only 1.01x to 1.07x of its limit, and `up and down curves swapped` at 1.10x to 1.19x (see 06-08 above). Raising the rms floor or k would let the mutants pass, so neither is changed.
- **W1 residual margin (06-10).** The whole-recording stop-duty profile test judges the stop flat below `FlatDelta` = 20 noise variances. Of the 40 fits (Arctic and fan2, seeds 21..40) the smallest measured gap is Arctic seed 21 at 23.3 (the plan recorded 24.0), a margin of 3.3 over 20; next are Arctic seed 31 at 44.7, seed 34 at 45.9 and seed 38 at 60.3. `FlatDelta` is not to be touched.
- **Arctic seed 28, stop.duty unobservable (maintainer-accepted at the 06-10 checkpoint).** The whole-recording gap is -4.17 noise variances (the 0.05 neighbour is slightly better than the chosen 0.06), so the recording does not separate the two duties and `stop.duty` is written `unobservable` with its reason; the stand-in value is the true 0.05. The acceptance bar for `TestRecoveryThresholds` is "nothing flat is written measured, and every measured stop is in band". This replaces the Arctic seed 33 case, which 06-10 resolved. **Correction 2026-11-14 (G-WR-01):** the -4.17 figure is wrong. It compares two objective values that are not at their minima; optimised, the gap is -31.4, so the whole recording clearly prefers 0.05. The acceptance at the 06-10 checkpoint rested on the wrong figure. The written file is unaffected (the stand-in is the true 0.05), and no verdict flips on the 40 synthetic fits.
- **WR-02, dwell-spacing warning not added.** 06-09 refuses a cmd line whose duty disagrees with its plan segment; the optional warning for dwell spacing in the reader was not added.
- **IN-01..IN-07 deferred** (review info findings, out of scope of the gap-closure pass by user decision 2026-11-13; see 06-REVIEW-DISPOSITION.md). IN-06 is verification warning W7: the calibration tests that guard the default tolerance are skipped by default.
- **Engine timing flake, seen once in 06-12.** `internal/engine` `TestEngineSetButtonSendsOneFrameAtTheEdge` failed once in a full parallel `make check` ("Snapshot.Buttons[usr1] is true after the up", engine_test.go:833) and passed on the re-run; same timing-sensitive family as the 06-05 and 06-06 engine entries. No engine file was touched by 06-12.

## Review of the gap-closure diff (06-REVIEW-GAPS.md)

Recorded 2026-11-14. Maintainer decision: no further gap pass in Phase 6 (D-34); all seven findings go to Phase 7.

- **G-WR-03, quantised cmd duty (do first in Phase 7).** The reader accepts a cmd duty within 0.005 of the plan, `compare` uses the cmd duty exactly. A rest cmd of 0.004 drops `start_latency` from the verdict without a word (metrics.go:116, 35 instead of 36 metrics, exit 0); a 10-bit quantised sweep duty gives metric names like `steady_up_0.34995112414467255`. A real board reports exactly such values, so this must be fixed before the first real recording is verified.
- **G-WR-01, G-WR-02, G-IN-01, stop-duty rule of 06-10.** The whole-recording gap (fit.go:514/:520) compares objective values that are not at their minima; no test fails when the "flat" half of the rule is removed; a clearly better neighbour is reported as "cannot separate". Revisit as one item when the stop duty of a real fan is fitted.
- **G-IN-02, G-IN-03, G-IN-04.** Two tolerance test rows pass without the fix; `report` maps internal render errors to `invalid_argument`; `simulate --plan foo --out foo` is refused as a plan file. Phase 7 or before milestone close.
