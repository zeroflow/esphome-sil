# Design

## Context

`MeterCore` (`meter_core.h`) sets ports to full scale (`max_`) on two paths:

- `failsafe(reason)` with reason `boot` (from `FanMeter::setup`), `disconnect` (from `api.on_client_disconnected` in `meter-common.yaml`, only when no subscribed client remains) or `abort`. `abort` comes from the host's `X` command, and from `FanMeter::command` when the backend never started.
- `switch_due()` when the queue is empty: the end of a plan, event `end`.

The host relies on one of these: `measure.Preflight` queues a 100 % hold, judges the reading, then ends the hold with `NativeBoard.Abort` (`X`) and expects the board to stay at 100 % until segment 0 (`EntryDuty = 1.0`, F-01). `run` also sends `X` on every way out, then disconnects.

The host twin (`meter-host.yaml`, used by `sil up` and the e2e meter tests) compiles the same `meter_core.h`. `meterfake` reimplements the device in Go for unit tests.

## Goals / Non-Goals

**Goals:**
- An unattended bench is quiet: 0 % whenever no measurement is running.
- Recordings made after the change enter segment 0 exactly as the committed ones did.
- No host code change and no protocol change.

**Non-Goals:**
- A configurable idle level. The measuring firmware has one job, so a fixed 0 % is enough.
- Changing the preflight (it still holds 100 % to read the fan's top speed).
- Measuring the boot clause on hardware (MEAS-02's boot clause has stayed code-path-only since 07-07; that does not change here).

## Decisions

**1. The level follows who asked: the board's own fail-safes go to 0 %, the host's `X` holds 100 %.**
`failsafe()` writes 0 for `boot` and `disconnect`, and `switch_due()` writes 0 at end of queue. `abort` keeps `max_`.

| Alternative | Why not |
|---|---|
| 0 % for `X` as well | Preflight → plan would coast for the time between the acknowledgement of `X` and segment 0, and new recordings would enter differently from r1–r3 and the hold-out. |
| A new host command for the preflight hand-over | Touches the protocol, `meterline` and the host for nothing `X` does not already do. |

**2. The `abort` path for "backend not running" keeps 100 %.**
That path is a broken board, not idle. It stays as it is, so its behaviour does not change by accident.

**3. Event and info text unchanged.**
`fs,boot|disconnect|abort,<t>`, `end,<seg>,<t>` and `fs=<reason>@<t>` already say what happened; the level follows from the reason, so `proto` stays 1. The host never reads a level from these events. It reads duties from the records' `k`, which come from `write_level`, so they report the new 0 correctly.

**4. `meterfake` mirrors the firmware rule exactly.**
Boot, disconnect and end-of-queue go to level 0; `X` goes to `MaxDuty`. `Duties()` docs change with it. Unit tests that assume 1.0 after boot or end-of-queue are updated, not worked around.

**5. OTA, not USB.**
`esphome upload ... --file /config/build/firmware.ota.bin` from the pinned image (`analyze/README.md`). The holder is stopped first so that nothing else holds the board, and USB stays the fallback if the board stops answering. Who runs the upload follows D-08: the maintainer, unless they hand it to the agent.

## Risks / Trade-offs

- **[Fan spins up briefly at the end of each run]** `run`'s exit `X` sets 100 % and the disconnect a moment later sets 0 %. In practice that is a few hundred milliseconds at most, too short for the fan to speed up noticeably. → Accept. If it is ever audible, `run` could skip `X` after a clean end of queue (a host change, out of scope).
- **[Preflight from a stopped fan]** The bench preflight so far always started near 100 %; now it starts from 0. F-07 measured about 16 s to full speed, and the P12 Pro reached about 1980 rpm in 20 s in r1. → `--preflight-settle-max` defaults to 30 s. The first bench run after the flash checks this, and a refusal would show its readings.
- **[Host crash mid-measurement now leaves the fan at 0 %]** The board cools nothing, so 0 % is as safe as 100 %; D-18 already says 100 % was not thermal protection.
- **[A Home Assistant client attached to the board]** It still blocks the disconnect fail-safe, exactly as before.
- **[Twin and fake drift]** The firmware level rule lives in two implementations (C++ core, Go fake). → The e2e host-twin test asserts the real core's levels; the fake's unit tests assert the same table.

## Migration Plan

1. Land the firmware, fake, tests and docs in one commit series; `make check` and the meter e2e tests are green.
2. `make analyze-firmware`, then OTA-flash the bench board.
3. Stop the holder (`reports/08/holder.pid` process group) and any leftover `fanoff`. Check the fan stops and `ss` shows no client on 6053.
4. One short `fan-analyze run` (the 14 s gate-2 probe plan) confirms that the preflight passes from a stopped fan and that the fan is at 0 % after the run.

Rollback: OTA-flash the previous `firmware.ota.bin` (rebuild from the commit before the change) and restart a holder if quiet is still wanted.
