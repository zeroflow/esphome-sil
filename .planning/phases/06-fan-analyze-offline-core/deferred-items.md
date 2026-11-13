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
