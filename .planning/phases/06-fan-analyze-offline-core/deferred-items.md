# Deferred items (Phase 06)

Out-of-scope discoveries, not fixed by the plan that found them.

## Found during 06-05

- `internal/engine` `TestEngineSnapshotCarriesCurrentRPM` failed once under the full parallel `make check` ("after the replacement bus_connected true synced false, want true and true", engine_test.go:650); it passed on 5 reruns alone with `-race` and on the next full engine run. Timing-sensitive under CPU load; no engine file was touched by 06-05.
- `internal/web` test binary hung once (until killed, past 3 minutes) inside the full parallel `make check`; `go test -race ./internal/web/` alone passes in 6.4 s. No web file was touched by 06-05.
