# Tasks

## 1. Firmware core

- [x] 1.1 In `analyze/firmware/components/fan_meter/meter_core.h`, make `failsafe()` write level 0 for reasons `boot` and `disconnect`, and keep `max_` for `abort`. Make `switch_due()` write 0 at end of queue. Update the comments that say 100 %. Verify: `make test-cpp` builds.
- [x] 1.2 Update `tests/cpp/test_meter_core.cpp`:
  - `empty_core_holds_100` becomes an empty core at 0: set levels `k=0`, sample record `S|1,100000,-1,0,...`.
  - Assert end-of-queue writes 0 on all four ports.
  - Add a case: `X` after a running plan writes 2047 on all four.

  Verify: `make test-cpp` passes.
- [x] 1.3 Check `analyze/firmware/vectors/meter_lines.tsv` and `internal/analyze/meterline` for any level that encodes the old idle (`k=2047` on records with `seg -1`). Change only vectors that describe the idle level, leave the grammar alone. Verify: `make test-cpp` and `go test ./internal/analyze/meterline/` pass.

## 2. Fake device and host side

- [x] 2.1 In `internal/analyze/meterfake/meterfake.go`: boot, disconnect and end-of-queue set level 0, `X` sets `MaxDuty`; update the `Duties` doc and the file header. Verify: `go test ./internal/analyze/meterfake/ ./internal/analyze/measure/ ./internal/cli/` passes. Fix tests that asserted 1.0 after boot or end of queue by changing the expectation, never by adding a workaround.
- [x] 2.2 Update the comments only, no logic: the `measure.EntryDuty` doc in `internal/analyze/measure/gaps.go` (entry is the preflight hold; the idle level is no longer 1.0), the `Preflight` doc and the deferred-abort comment in `internal/cli/analyze_run.go` ("commands 100 % before disconnect; the board then idles at 0 %"). Verify: `make vet fmt-check`.
- [x] 2.3 Update `internal/analyze/measure/bench_failsafe_test.go`: the disconnect, silent and boot expectations become 0 %, and the abort expectation stays 100 %. Verify: `go test -run 'TestFailsafeHelpers' ./internal/analyze/measure/` passes and `go vet` is clean. The bench-gated tests skip without `SIL_BENCH_DEVICE`; they run in task 4.3.

## 3. Host twin end to end

- [x] 3.1 Update `e2e/meter_test.go`:
  - `TestMeterHostFailsafe` expects all four ports at 0 % within 3 s after the kill.
  - Any end-of-run state check expects 0 % after disconnect.
  - Add one check that port 1 is at 100 % right after the preflight's `X`, before segment 0.

  Verify: `make e2e E2E_RUN='TestMeter'` passes.
- [ ] 3.2 Run `make check`. Verify: it passes.
  - Not passing on 2026-12-07, for reasons outside this change: `TestFanAnalyzeRunAbort/interrupted` fails on a clean `HEAD` as well (6 of 6 repeated runs, segment 13 outside 9..12); `internal/engine` and `internal/supervisor` (uncommitted test edits in the tree) failed once each under load and pass on rerun. Every test this change touches passes, including `make test-cpp` and `make e2e E2E_RUN='TestMeter'`.

## 4. Docs, requirement, bench

- [x] 4.1 Update `analyze/README.md`: the intro sentence, "The board cools nothing ... (D-18)", the Aborting paragraph and the fail-safe notes now describe 0 % idle and `X` at 100 %. Update `.planning/REQUIREMENTS.md` MEAS-02: "sets all fans to 0 % on boot, on disconnect and at end of plan; the host's stop holds 100 %", with a dated note naming this change. Verify: `grep -n "100 %" analyze/README.md` shows only the preflight, `X` and the `--preflight-*` lines.
- [x] 4.2 `make analyze-firmware` builds `analyze/firmware/build/firmware.ota.bin`. Stop the holder and any leftover `fanoff`:

  ```
  p=$(cat reports/08/holder.pid) && kill -TERM -- "-$p"; rm -f reports/08/holder.pid; pkill -TERM -x fanoff || true
  ```

  Then OTA-flash with `esphome upload` from the pinned image, per `analyze/README.md` "OTA afterwards". The maintainer flashes unless they hand the step over (D-08). Verify: the upload reports success and the board answers on 6053.
- [x] 4.3 Bench check:
  - The fan is still after the flash, with 0 established connections to 6053.
  - The 14 s gate-2 probe plan (`reports/08/gate2-plan.toml`) passes its preflight from a stopped fan.
  - About 5 s after `run` exits, the fan is still (`run`'s exit `X` holds 100 % for an instant, then disconnect sets 0 %).
  - Run `TestBenchFailsafeDisconnect` and `TestBenchFailsafeAbort` with the bench env loaded.

  Verify: all pass and the fan is audibly off afterwards.
- [x] 4.4 Retire the holder: move the todo `.planning/todos/pending/2026-12-06-meter-firmware-idle-at-0-percent.md` to done, with a line naming this change. Delete `reports/08/holder*` (gitignored). Verify: `ps` shows no `fan-analyze run` and no `fanoff` process.

## Workflow follow-up

- Archive the change after the bench check in 4.3 passed (`openspec archive meter-idle-zero`).
