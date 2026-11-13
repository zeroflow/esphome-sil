# Deferred items (Phase 06)

Out-of-scope discoveries, not fixed by the plan that found them.

## Found during 06-05

- `internal/engine` `TestEngineSnapshotCarriesCurrentRPM` failed once under the full parallel `make check` ("after the replacement bus_connected true synced false, want true and true", engine_test.go:650); it passed on 5 reruns alone with `-race` and on the next full engine run. Timing-sensitive under CPU load; no engine file was touched by 06-05.
- `internal/web` test binary hung once (until killed, past 3 minutes) inside the full parallel `make check`; `go test -race ./internal/web/` alone passes in 6.4 s. No web file was touched by 06-05.

## Found during 06-06

- `TestRecoveryBands/fan2/seed26` fails at `SIL_ANALYZE_SEEDS=8`: `curve.up` at duty 0.20 is 549 rpm against a true 583 (34 rpm, strict band 30; one 5 s dwell tail, ~2.8 sigma). Maintainer accepted it as a known flake on 2026-11-13; 06-08 (20-seed calibration) should resolve it: longer low dwell or tail, or a sigma-based band for the lowest curve points.
- `internal/engine` `TestEngineReplugSwapsFanAndResetsToRest` hit a truncated bus frame once under load in full `make test`; passes alone. Same timing-sensitive family as the 06-05 entries.
