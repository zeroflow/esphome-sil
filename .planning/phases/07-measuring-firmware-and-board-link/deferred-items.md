# Phase 7 deferred items

- **internal/engine flaky test (found in 07-05, out of scope):** `TestEngineReplugHoldFanClimbsToMinRPM` once failed `make check` with "Fail in goroutine after TestEngineReplugHoldFanClimbsToMinRPM has completed" (`internal/engine/engine_test.go:64`, the firmware double's `readLoop` calling `t.Errorf` after the test ended) while `internal/cli` ran in parallel. The package passes `go test -race -count=3` on its own. Not touched by any Phase 7 plan.
