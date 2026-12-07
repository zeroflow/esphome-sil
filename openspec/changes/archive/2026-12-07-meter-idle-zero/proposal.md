# Proposal

## Why

The measuring firmware (`analyze/firmware`) puts every fan port to 100 % on boot, when the host disconnects and when a plan ends. The board cools nothing, so this is only a defined bench state, and a loud one: the bench fan runs at full speed whenever no `sil fan-analyze run` is connected. Since Phase 8 the bench has been kept quiet by a workaround, a shell loop that restarts `fan-analyze run` on a 0 % plan every two hours. That loop occupies the board's one API client slot and has to be stopped by hand before every measurement. The maintainer wants 0 % as the default outside a measurement (todo `2026-12-06-meter-firmware-idle-at-0-percent`).

## What Changes

- The board's own fail-safes, on boot, on disconnect of the last subscribed client and at the end of the queued plan, set every port to **0 %** instead of 100 %. **BREAKING** for MEAS-02 / Phase 7 decision D-18, whose wording changes from "100 % on boot and disconnect" to "0 %".
- The host-commanded stop `X` still holds every port at **100 %**. The preflight ends its hold with `X` and every recording enters segment 0 from that hold (`measure.EntryDuty = 1.0`, F-01). Keeping `X` at 100 % keeps new recordings comparable with the committed real fixtures and needs no host code change.
- The fake device `meterfake` and the host twin, which share `meter_core.h`, follow the same levels. The fail-safe tests change their expected level.
- The bench board receives the new firmware over the air (OTA; `analyze/README.md`, "OTA afterwards").
- The idle holder (the shell loop around `fan-analyze run` started in 08-01, and the earlier out-of-repo `fanoff`) is stopped and retired.
- The board protocol stays `proto=1`; the info line and the event grammar are unchanged.

## Capabilities

### New Capabilities

- `measuring-firmware`: the fan levels the measuring firmware sets on its own (boot, disconnect, end of plan) and on the host's stop command, and what the host may rely on about them.

### Modified Capabilities

None; no specs exist yet.

## Impact

- **Firmware:** `analyze/firmware/components/fan_meter/meter_core.h` (`failsafe`, `switch_due`). The C6 build and the host twin (`meter-host.yaml`, run by `sil up`) both compile it.
- **Host side:** `internal/analyze/meterfake` (boot, disconnect, end-of-queue levels). Only comments change in `internal/analyze/measure` (`EntryDuty` and the preflight docs). No change to `run`, `Preflight` or `NativeBoard.Abort`.
- **Tests:**
  - `tests/cpp/test_meter_core.cpp` (`make test-cpp`, part of `make check`): `empty_core_holds_100` and the end-of-queue expectations.
  - `e2e/meter_test.go`: `TestMeterHostFailsafe` and any end-state checks.
  - `internal/analyze/measure/bench_failsafe_test.go`: bench-gated, the disconnect, silent and boot expectations.
  - `internal/analyze/firmwarecfg` and `analyze/firmware/vectors/meter_lines.tsv`, only if they encode a level. They do not appear to today.
- **Docs and requirements:** `analyze/README.md` (fail-safe, D-18 and abort paragraphs), `.planning/REQUIREMENTS.md` MEAS-02 and its note.
- **Bench:**
  - One OTA flash.
  - The first run after it starts its preflight from a stopped fan, about 16–20 s of spin-up inside the existing 30 s `--preflight-settle-max`.
  - The holder process and its notes in `reports/08/` are retired.
