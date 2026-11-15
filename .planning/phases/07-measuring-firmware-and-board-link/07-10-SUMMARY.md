---
phase: 07-measuring-firmware-and-board-link
plan: 10
subsystem: measuring-firmware-host-twin
tags: [host-twin, sim-bus, count-sensor, contract-test, keepalive, fail-safe, meas-05, anlz-07]
status: complete

requires:
  - phase: 07-04
    provides: "fan_meter component, meter_core.h, meter-common.yaml (no fan_meter key, no boot automation)"
  - phase: 07-05
    provides: "measure.DialMeter, NewNativeBoard, Run, recording.Read"
  - phase: 07-09
    provides: "`run` with the preflight, abort and gap rule (TestMeterHostFailsafe drives the built `run`)"
  - phase: 07-13
    provides: "the config lint over meter-common.yaml and the pin golden (stock_ports)"
provides:
  - "sim_bus `mode: count` (SimCountSensor, key ppr default 2): cumulative pulses as the integral of the pushed rpm, floor, reset on connect and disconnect"
  - "analyze/firmware/meter-host.yaml: the measuring firmware on host: behind the sim-bus for `sil up --config`, its own complete fan_meter block, one Stock Fan 1 Speed"
  - "fan_meter host backend (backend_sim.cpp, USE_FAN_METER_SIM, port key `count`), MeterBackend::poll() hook, firmware id host-<esphome>"
  - "e2e TestMeterContract, TestMeterHostRun, TestMeterHostFailsafe, TestMeterStrayConnection; C++ test_sim_count in test-cpp and test-cpp-image"
  - "host board id convention sil-host-meter-rev0.0"
affects: [07-11, 07-12]

actuals:
  tokens: 11264    # chars/4 over the added lines of the two code commits outside .planning/ (the plan estimated 110000)
  tasks: 2
  commits: 2
plan_head_before: 56178f8c9713bf55f50043a370b908861d111f97
plan_head_after: ab40b931d70dd14b42427d58276fc38829e5a952

tech-stack:
  added: []
  patterns:
    - "A host backend without timer tasks samples and switches from a poll() hook on absolute targets and stamps the instant it actually ran, with the count integrated up to that instant"
    - "A count integral is kept as sum(rpm*ppr*dt_us) and divided by 6e7 only at read time, so a whole number of pulses is exact and floor() never loses one"
    - "A test double of the clock is one virtual member (now_us_), not a global"

key-files:
  created:
    - analyze/firmware/meter-host.yaml
    - analyze/firmware/components/fan_meter/backend_sim.cpp
    - e2e/meter_test.go
    - tests/cpp/test_sim_count.cpp
    - tests/cpp/stubs/esphome/core/defines.h
    - tests/cpp/stubs/esphome/components/sensor/sensor.h
  modified:
    - components/sim_bus/sensor.py
    - components/sim_bus/sim_sensor.h
    - components/sim_bus/sim_sensor.cpp
    - components/sim_bus/__init__.py
    - analyze/firmware/components/fan_meter/__init__.py
    - analyze/firmware/components/fan_meter/fan_meter.h
    - analyze/firmware/components/fan_meter/fan_meter.cpp
    - tests/cpp/stubs/esphome/core/component.h
    - tests/cpp/stubs/esphome/core/log.h
    - Makefile
    - analyze/README.md
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md

key-decisions:
  - "COUNT-INTEGRATOR (RESEARCH Q7) taken as planned: no portN.pulses channel; protocol/PROTOCOL.md, protocol/vectors/frames.tsv, the engine and go.mod/go.sum are unchanged"
  - "The stock sensor and the count sensor of a port both listen on portN.rpm: check_unique_channels exempts `mode: count` (the manifest then holds the chan twice, which engine.checkManifest already takes once)"
  - "The host sampler and switch run from FanMeter::loop() through MeterBackend::poll(), with esphome: loop_interval: 5ms; the C6 timing claims (S6) are not made for the host"
  - "The host info text says fw=host-<esphome version>, so a host recording cannot be taken for the board's c6- build"

requirements-completed: []  # MEAS-05 is also declared by 07-12 and ANLZ-07 by 07-03, 07-11 and 07-12 (07-11 and 07-12 not done): both stay open

coverage:
  - id: D1
    description: "`sil up --config analyze/firmware/meter-host.yaml` runs the measuring firmware on host: with the board's entities, core, grammar and 11-bit quantisation; the Go NativeBoard records a short plan from it and `verify` reads the recording"
    requirement: ANLZ-07
    verification:
      - kind: e2e
        ref: "TestMeterHostRun: 5 segments, 900 of 900 samples, 0 gaps, 1800 rpm from the counts at full duty, header board sil-host-meter-rev0.0 port 1 sample_ms 50, `verify` exit 1 (tolerance_exceeded, never 2)"
        status: pass
    human_judgment: false
  - id: D2
    description: "The Go native API client is contract-tested against the host firmware: entities by name and no others, DeviceInfo 2026.10.1, keepalive answered over a long idle, commands afterwards, info text"
    requirement: MEAS-05
    verification:
      - kind: e2e
        ref: "TestMeterContract: entity set equals the four meter entities + Stock Fan 1 Speed (stock_ports of the 07-13 golden); esphome_version 2026.10.1; 160 s idle with Err nil; I and C,50,10 answered (proto 1, ports 4, max_duty 2047, fw host-2026.10.1)"
        status: pass
    human_judgment: false
  - id: D3
    description: "On the host firmware the fail-safe behaves as on the board: a killed run client leaves 100 % on all four ports, an unauthenticated stray connection changes nothing"
    requirement: MEAS-05
    verification:
      - kind: e2e
        ref: "TestMeterHostFailsafe (SIGKILL 10 s into the plan with port 1 at 0: all four ports 1.0 at the first status poll, 5.9 ms after the kill, limit 3 s); TestMeterStrayConnection (garbage and empty strays: duties 0.3/1/1/1 for 5 s, the held segment sees no fs event)"
        status: pass
    human_judgment: false
  - id: D4
    description: "The count integrator is exact for whole pulses and pinned on stub headers"
    requirement: ANLZ-07
    verification:
      - kind: unit
        ref: "tests/cpp/test_sim_count.cpp, 33 checks, in make test-cpp and make test-cpp-image (image gcc); a round-for-floor, a no-reset and a 1e-9 downward-bias mutant each fail it"
        status: pass
    human_judgment: false
---

# Phase 7 Plan 10: The measuring firmware's host twin Summary

**`sil up --config analyze/firmware/meter-host.yaml` now runs the measuring firmware on the ESPHome host platform (new sim_bus `mode: count` integrating the pushed rpm into pulses, a polled host backend for the same `meter_core.h`), and the Go native API client, the NativeBoard and the fail-safe are contract-tested against it.**

## Performance

- **Duration:** not timed end to end (one session; the e2e runs dominate: TestMeter 4.5 min, the regression set 3.8 min, `make check` 4.5 min each)
- **Tasks:** 2 (task 1 a tracer, task 2 auto/TDD)
- **Commits:** 2 measured in `plan_head_before..HEAD` (before this summary's own commit)
- **Files:** 6 created, 12 modified (the stubs, the Makefile, the README and deferred-items included)

## Accomplishments

- **Task 1 (tracer), `f000a2f`:** `SimCountSensor` (sensor.py mode, header, source), the host codegen of `fan_meter` (`count` required on host and refused on esp32, `USE_FAN_METER_SIM`), `MeterBackend::poll()` called from `FanMeter::loop()`, `backend_sim.cpp`, `meter-host.yaml`, `TestMeterHostRun`. The host build compiled and ran on the first attempt; 900 of 900 samples and 1800 rpm from the counts at full duty.
- **Task 2, `ab40b93`:** `TestMeterContract`, `TestMeterHostFailsafe`, `TestMeterStrayConnection`, `tests/cpp/test_sim_count.cpp` (33 checks) wired into `make test-cpp` and `make test-cpp-image`, the stubs the sensor needs, a README section for the host twin.

## Results worth knowing

| Check | Result |
|-------|--------|
| TestMeterHostRun | PASS; 45 s plan, 900 samples (no gaps), full-duty rpm 1799/1800 from the counts; `verify` exit 1 on the short plan, so the holdout fallback of the planning note was not needed |
| TestMeterContract | PASS, 164..168 s (160 s idle); entity set exact; `esphome_version` 2026.10.1; info `proto=1;ports=4;max_duty=2047;fw=host-2026.10.1` |
| TestMeterHostFailsafe | PASS; port 1 at 0 ten seconds into the plan, all four ports 1.0 at the first status poll after SIGKILL (5.9 ms, so the real latency is below the poll; limit 3 s) |
| TestMeterStrayConnection | PASS; duties 0.3/1/1/1 held for 5 s after a 16-byte garbage stray and an empty stray, no `fs` event seen by the NativeBoard |
| `make test-cpp`, `make test-cpp-image` | pass (protocol 66, txcap, meter core 140, sim_count 33) |
| `make analyze-firmware-offline-check` (ANALYZE_SECRETS=example) | the C6 build still compiles offline; app binary +32 bytes (0xd8290 to 0xd82b0) for the `poll()` hook; `analyze/firmware/build/` untouched, nothing flashed |
| Regression of the sim_bus sensor e2e tests | PASS: TestPressTracer, TestPressVocabulary, TestEnvSet, TestSetVocabulary, TestRev33Entities, TestHAHint, TestGuardsCompile, TestRPMMean, TestFakePeer, TestHubSession, TestModelThreshold, TestModelV2Curves, TestCodegenValidation |
| `make check` | exit 0 on the third run (see Issues Encountered); `go.mod`, `go.sum`, `protocol/PROTOCOL.md`, `protocol/vectors/frames.tsv` unchanged |

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Two sim_bus sensors on one channel were refused by IO-06**
- **Found during:** Task 1, reading `check_unique_channels` before writing the YAML.
- **Issue:** the plan's `meter-host.yaml` has a `mode: count` sensor and the `Stock Fan 1 Speed` window_mean sensor on `port1.rpm`; the hub's final validation rejects "duplicate sim_bus channel".
- **Fix:** the check skips `mode: count` sensors (comment in `components/sim_bus/__init__.py`). The hub already routes an `in` frame to every child of the channel, and the manifest then carries the `chan` frame twice; `engine.checkManifest` keeps the first of two, so the simulator needed no change. `TestCodegenValidation` (duplicate channels between the other modes) still passes. PROTOCOL.md says nothing about duplicate `chan` frames and was not touched; a note there is a docs task for whoever next edits the protocol.
- **Files:** `components/sim_bus/__init__.py`. **Commit:** `f000a2f`.

**2. [Rule 1 - Bug] The count accounting moved backwards with the clock**
- **Found during:** Task 2, by the new `bad_rates_and_clocks` check.
- **Issue:** `advance_()` set the accounting point to `now` even when `now` was earlier, so a later call re-integrated an interval already counted. `CLOCK_MONOTONIC` does not step back, but the sensor must not depend on it.
- **Fix:** the accounting point only moves forward. **Files:** `sim_sensor.cpp`. **Commit:** `ab40b93`.

**3. [Rule 1 - Bug] The e2e file used the wall clock (`TestNoWallClock`)**
- **Found during:** the first `make check` after Task 2.
- **Fix:** `clock.WithTimeout(.., sysClock, ..)`, `sysClock.Deadline(0)` for the header date, a context dialer for the stray connection. **Commit:** `ab40b93`.

### Additions the plan did not list (inside its files)

- **`MeterBackend::poll()` (virtual, default empty) in `fan_meter.h`**, called from `FanMeter::loop()`: the plan names a "loop() hook" and this is it; the C6 build gets one empty virtual call per loop (+32 bytes).
- **Firmware id `host-<esphome version>`** on the host build (`FAN_METER_FW` in `fan_meter.cpp`): the plan did not say; `c6-` on a host twin would let a host recording look like the board's.
- **`esphome: loop_interval: 5ms`** in `meter-host.yaml`: the default 16 ms loop would put up to 16 ms of jitter on the 50 ms sample grid and cannot serve `--sample-ms 10`.
- **`count_sensor_id` in fan_meter's `__init__.py`:** the `count` key is validated as the id of a `SimCountSensor` (lazy import, because the ESP32 build has no sim_bus) and refused on esp32 with a message, instead of leaving a wrong id to a C++ compile error.
- **README section** "The host twin (07-10)" in `analyze/README.md` and a layout line.

### Interpretations (not deviations, recorded for the maintainer)

- **160 s idle instead of 70 s in `TestMeterContract`.** ESPHome sends its keepalive ping after 60 s without client traffic and drops the client 150 s after the last traffic when the ping is not answered (`api_connection.cpp`, `KEEPALIVE_DISCONNECT_TIMEOUT` = 2.5 x 60 s). A 70 s idle would pass for a client that never answers pings, so it would not show "the ping was answered"; 160 s does. The plan's 70 s is a lower bound of this wait.
- **"SIGKILLed 10 s into the run"** is read as 10 s into the plan: the test waits for port 1's duty to drop (the preflight holds 100 % before it), sleeps 10 s inside the first rest at 0, checks port 1 is still at 0, then kills. A kill during the preflight would pass trivially at 1.0.
- **`TestMeterStrayConnection` holds the duty with `NativeBoard.Segment`** (0.3 for 20 s, no lookahead) rather than a raw `Q`: the NativeBoard fails the segment on an unexpected `fs` event, so a nil error is also "no fs event seen". The strays are a 16-byte random write and an empty connect, both closed at once.
- **The regression command of the acceptance criteria (`TestRev33|TestIO`) matches one test** (`TestRev33Entities`; no test name starts with TestIO). The sim_bus sensor tests were run by name instead (list in the results table).
- **The short plan scored without the holdout fallback:** `verify` exits 1 (`tolerance_exceeded`), never 2, on the 45 s plan.

## Interaction with the accepted 07-FINDINGS dispositions

- **F-01 (gap plan):** untouched. `TestMeterHostFailsafe` runs the built `run`, so its preflight leaves the simulated fan at 100 % before the first rest, the entry F-01 describes; nothing here judges the recording of it. `TestMeterHostRun` calls `measure.Run` directly without a preflight and starts from rest.
- **F-07 (07-09's poll):** the simulated Arctic of the library reaches full speed in a few seconds, so the host preflight settles at once; the 16 s spin-up of the real fan is a board property and is not exercised here.
- **F-02 (07-11), F-03, F-06, F-08, F-09 (Phase 8), F-04 (7.1):** not touched. The host leg's fit recovery (07-12) is where the count integrator's arrival jitter is judged; this plan does not tune it (COUNT-INTEGRATOR).

## Requirements

- **MEAS-05 stays open:** also declared by 07-12 (not done). This plan delivers the contract test against the host firmware (names, device info, keepalive, command after idle, fail-safe, strays).
- **ANLZ-07 stays open:** also declared by 07-11 and 07-12 (not done), and 07-03. This plan delivers the host leg's board and its integrator; the recovery run itself is 07-12.

## Authentication gates

None. The bench was not used. The tests dial 127.0.0.1 with the instance key from `sil status`; no address, key, SSID or MAC of the real board appears in any file or commit.

## Known Stubs

None.

## Threat Flags

None beyond the register: T-07-29 (the host API listens on all interfaces during e2e, the tests dial 127.0.0.1; unchanged for every `sil` instance), T-07-30 mitigated by `TestMeterStrayConnection`, T-07-SC mitigated (no dependency added; `git diff --exit-code go.mod go.sum` clean).

## Issues Encountered

- `make check` needed three runs. Run 1: `TestNoWallClock` (my e2e file, fixed, deviation 3) and `TestEngineEnvResendEvery10s`. Run 2: `TestEngineReplugSwapsFanAndResetsToRest`. Run 3: exit 0. Both engine tests pass alone (`go test -race -count=3`); this plan changed no engine file; recorded as the fifth engine flake in `deferred-items.md`, not fixed, as instructed.
- No process is left running; no board was touched (no flash, no OTA, no bench run).

## Leftover state

The real board is as 07-09 left it (running the measuring firmware, no client). The flashed binary's `fan_meter` sources are now ahead of it by the `poll()` hook and the `FAN_METER_FW` macro; nothing about the board's behaviour changes, and `analyze/firmware/build/` still holds the build the 07-06 hashes in `testdata/real/README.md` describe.

## Self-Check

## Self-Check: PASSED

Found: `analyze/firmware/meter-host.yaml`, `analyze/firmware/components/fan_meter/backend_sim.cpp`, `e2e/meter_test.go`, `tests/cpp/test_sim_count.cpp`, `class SimCountSensor` in `components/sim_bus/sim_sensor.h`, `CLOCK_MONOTONIC` in `backend_sim.cpp`, `sil_port` in `meter-host.yaml`; the four `TestMeter*` functions; commits `f000a2f` and `ab40b93`; acceptance greps: `^fan_meter:` 1 in meter-host.yaml and 0 in meter-common.yaml, `count: count[1-4]` 4, `output: pwm_fan[1-4]` 4.
