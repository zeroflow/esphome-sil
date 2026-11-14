---
phase: 07-measuring-firmware-and-board-link
plan: 04
subsystem: measuring-firmware
tags: [esphome, esp32-c6, esp-idf, pcnt, ledc, external-component, docker-build, fail-safe]

requires:
  - phase: 07-measuring-firmware-and-board-link
    provides: "07-01 meter_core.h (sequencer, batcher, fail-safe) and the meterline entity names"
provides:
  - "analyze/firmware/components/fan_meter: ESPHome external component binding meter_core.h to four PCNT units, esp_timer and the stock ledc outputs"
  - "analyze/firmware/meter-common.yaml + meter-c6.yaml: the measuring firmware for the Rev 4.0 B-sample (hardware-rev-4.0a.yaml pins, one stock cross-check on port 1)"
  - "analyze/firmware/build.sh + make analyze-firmware: pinned-image build, one-time ESP-IDF fetch, offline afterwards, --config mode"
  - "analyze/README.md: build, secrets, USB flash, OTA, bench env file, bench rules"
  - "Spike S3 numbers (cold-cache C6 build, offline rebuild)"
affects: [07-06, 07-07, 07-10, 07-12, 07-13]

actuals:
  tokens: 9700
  tasks: 3
  commits: 3

plan_head_before: ac58506dbed2fe59ae77c3e743ed05d9ec8df47c
plan_head_after: 305f6804af7c242d7ec87e36c16c133aeba6de27

tech-stack:
  added: []
  patterns:
    - "One complete fan_meter block per platform file; the shared package holds no list the platform repeats"
    - "Two-phase backend: constructible and safe (set_level, lock, cancel) before start() allocates hardware, so the boot fail-safe precedes every allocation"
    - "Build script stages sources into the cache dir, mounts the repo never, removes staged secrets on exit"

key-files:
  created:
    - analyze/firmware/components/fan_meter/__init__.py
    - analyze/firmware/components/fan_meter/fan_meter.h
    - analyze/firmware/components/fan_meter/fan_meter.cpp
    - analyze/firmware/components/fan_meter/backend_pcnt.cpp
    - analyze/firmware/meter-common.yaml
    - analyze/firmware/meter-c6.yaml
    - analyze/firmware/secrets.example.yaml
    - analyze/firmware/build.sh
    - analyze/README.md
  modified:
    - Makefile
    - .planning/phases/07-measuring-firmware-and-board-link/07-CONTEXT.md
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md

key-decisions:
  - "Maintainer choice pins:rev40a-b-sample: hardware-rev-4.0a.yaml (ledc GPIO1/0/7/6 not inverted, tach GPIO18/14/20/19); D-06 amendment line dated 2026-11-14 in 07-CONTEXT.md; no silkscreen revision given"
  - "Maintainer choice xcheck:one-port1: one stock pulse_counter 'Stock Fan 1 Speed' on GPIO18; the locked D-16 wording, no D-16 amendment"
  - "FanMeter::setup (priority HARDWARE - 1) is the only boot trigger and calls core.boot() before the backend allocates PCNT units or timers; the measuring YAML has no on_boot"
  - "Disconnect fail-safe only under not api.connected state_subscription_only; no heartbeat, lease or Wi-Fi-loss trigger (D-18, OQ2-WIFI)"
  - "Sampler esp_timer uses skip_unhandled_events so a late timer task does not replay ticks with near-identical stamps"
  - "A command arriving after a failed backend start refuses by running the abort fail-safe (ports stay at 100 %)"

requirements-completed: []  # MEAS-01..04 are also declared by sibling plans of phase 7 without a SUMMARY yet; the shared-ID gate (requirements.ready-ids) left all four open

coverage:
  - id: D1
    description: "make analyze-firmware builds meter-c6.yaml through the pinned image from an empty cache (one-time ESP-IDF fetch) into firmware.factory.bin and firmware.ota.bin, then rebuilds with --network none after a YAML change"
    requirement: MEAS-04
    verification:
      - kind: integration
        ref: "ANALYZE_SECRETS=example make analyze-firmware (cold 365 s exit 0; offline rebuild 5 s exit 0; ANALYZE_DRY_RUN=1 prints --network none once the cache exists)"
        status: pass
    human_judgment: false
  - id: D2
    description: "The merged, validated configuration has exactly four fan_meter ports (pwm_fan1..4, ledc_channel 0..3); three ports or a port without ledc_channel is a config error"
    requirement: MEAS-03
    verification:
      - kind: integration
        ref: "analyze/firmware/build.sh --config piped through the plan's grep checks (1234 / 0123); negative runs with three ports and with port 4 lacking ledc_channel both fail config"
        status: pass
    human_judgment: false
  - id: D3
    description: "The firmware sets all four ports to 100 % on boot and on API disconnect by configuration, with no flash-writing component"
    requirement: MEAS-02
    verification:
      - kind: other
        ref: "acceptance greps: one state_subscription_only, zero on_boot, no fan/globals/captive_portal/improv_serial/esp32_improv/json key, no restore_value true; boot order read in FanMeter::setup"
        status: pass
    human_judgment: true
    rationale: "Compiled and configured, not run on a board; whether the C6 holds 100 % at boot and on a dropped link is spike S4 (07-07) with the maintainer watching"
  - id: D4
    description: "The instrument counts four tach inputs with four PCNT units (rising edge, 13 us filter, accum_count) beside one stock ISR cross-check on port 1, writing duty through the stock ledc output at 25 kHz"
    requirement: MEAS-03
    verification:
      - kind: other
        ref: "cold build compiled and linked backend_pcnt.cpp for esp32-c6-devkitm-1 (flash 48.2 %, RAM 31.7 %)"
        status: pass
    human_judgment: true
    rationale: "Compiles; PCNT and ISR sharing one pad, the 11-bit ledc depth (A5) and the pin table run first on the real board in spikes S0, S1, S5 (07-06)"
  - id: D5
    description: "analyze/README.md lets the maintainer build, set secrets, flash over USB and OTA and set the bench env file with placeholders only"
    requirement: MEAS-04
    verification:
      - kind: other
        ref: "Task 3 grep check: all required terms present, no IPv4 outside 192.0.2.0/24, no MAC"
        status: pass
    human_judgment: true
    rationale: "The flash commands are written from the pinned image's esptool and esphome upload options and were not run against a board (flashing is the maintainer's step, D-08)"

duration: 20min
completed: 2026-11-14
status: complete
---

# Phase 07 Plan 04: Measuring firmware build for the Rev 4.0 board Summary

**ESPHome `fan_meter` component (four PCNT units, esp_timer sampler/switch, ledc through the stock outputs) plus meter-c6.yaml and a pinned-image `make analyze-firmware` that fetches the ESP-IDF toolchain once (365 s) and rebuilds offline (5 s).**

## Performance

- **Duration:** about 20 min of this continuation (Task 1 was decided in an earlier dispatch)
- **Resumed:** 2026-11-14T22:50Z, **Completed:** 2026-11-14T23:12Z
- **Tasks:** 3 (decision, tracer, auto)
- **Files modified:** 12 (9 created, Makefile, 07-CONTEXT.md, deferred-items.md)

## Task 1: maintainer decisions (recorded)

| Group | Choice id | Result |
|-------|-----------|--------|
| pins | `pins:rev40a-b-sample` | `hardware-rev-4.0a.yaml`: ledc GPIO1/0/7/6 at 25 kHz not inverted, tach GPIO18/14/20/19 (fan 1..4). No silkscreen revision given. |
| xcheck | `xcheck:one-port1` | One stock `pulse_counter` `Stock Fan 1 Speed` on GPIO18 (`use_pcnt: false`). Locked D-16 wording; no D-16 amendment. |

The D-06 amendment line is in `07-CONTEXT.md` (commit `a8984c7`). The ramp was not a choice: D-13 amendment, step-and-hold primitives, host-walked 1 % stairs.

## S3 (for 07-SPIKES.md): cold-cache ESP32-C6 build, measured in the repo path

Run on this host (Linux, docker) with the default cache `~/.cache/sil/analyze-firmware`, which did not exist before.

| Measure | Result |
|---------|--------|
| Cold build, network on (`ANALYZE_SECRETS=example make analyze-firmware`) | exit 0 in **365 s** wall (ESP-IDF 5.5.6 framework plus cmake 3.30.2, riscv32-esp-elf esp-14.2.0_20260121 and esp-rom-elfs downloaded) |
| Cache size afterwards | **3.2 GB** total: `cache/` 2.9 GB (tools 2.2 GB, frameworks 545 MB, penvs 73 MB, ccache 50 MB, component_mirror 3.6 MB), `build/` 338 MB |
| Firmware | `firmware.factory.bin` 950,928 B, `firmware.ota.bin` 885,392 B; app 0xd8290 B, 52 % of the 0x1c0000 partition free; flash 48.2 %, RAM 31.7 % |
| Offline rebuild after a YAML change (`sample_ms` 100 to 110 plus a comment, restored afterwards) | exit 0 in **5 s**, `--network none` (dry run prints it once `cache/idf/frameworks` exists; no fetch notice) |
| Concurrency | two simultaneous `build.sh --config` runs both exit 0 (flock) |

These match the RESEARCH numbers (372 s, 3.0 GB, 11 s) within noise; the C++ compiled on the first attempt.

## Task 2 opening lines of `FanMeter::setup` (boot order, MEAS-02)

```cpp
this->backend_ = make_backend(this->ports_, this->filter_us_);
...
this->core_ = std::make_unique<core::MeterCore>(*this->backend_, *this, "c6-" ESPHOME_VERSION, ...);
// MEAS-02: all four ports to 100 % first. Nothing below may run before this line ...
this->core_->boot();
if (!this->backend_->start(this->core_.get(), this->core_->sample_ms())) { ... mark_failed(); return; }
```

`get_setup_priority()` returns `setup_priority::HARDWARE - 1.0f`; `start()` (PCNT units, timers) runs only after `boot()`.

## Accomplishments

- `fan_meter` ESPHome component: schema with exactly four ports (`cv.Length(min=4, max=4)`), `tach_pin` and `ledc_channel` required on esp32, timing limits identical to `meter_core.h`, IDF `esp_driver_pcnt` and `esp_driver_ledc` included.
- C6 backend: PCNT unit per tach pin (rising counted, falling held, 13 us filter, watch points at both 16-bit limits), periodic and one-shot `esp_timer`s on the timer task, `ledc_get_duty`/`ledc_get_freq` diagnostics, portMUX lock.
- `meter-common.yaml` (API `batch_delay 0ms`, `reboot_timeout 0s`, disconnect fail-safe, command and three text entities) and `meter-c6.yaml` (wifi `power_save_mode none`, Noise key and OTA password from secrets, four 25 kHz ledc outputs on explicit channels, the stock cross-check, the single complete `fan_meter` block).
- `build.sh`: image identical to `fwbuild.Image`, `--pull=never`, network only while the toolchain is absent, sources staged in the cache (repo never mounted), secrets staged and removed on exit, flock, `--config`, `ANALYZE_DRY_RUN`.
- `analyze/README.md` for the first flash, with the S3 numbers, both maintainer choices and the ramp rule.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] The example Noise key cannot be a plain placeholder**
- **Found during:** Task 2 (`build.sh --config`)
- **Issue:** `esphome config` rejects both a non-base64 `CHANGE-ME` and the all-zeros key ("The all-zeros key is reserved"), so the build with example secrets could not validate.
- **Fix:** `secrets.example.yaml` carries base64 of 32 bytes of 0x01 with a comment that it protects nothing; wifi SSID and OTA password placeholders were made distinct (`CHANGE-ME-ssid`, `CHANGE-ME-ota`) because ESPHome's configuration dump maps a secret value back to a name and showed the SSID as `!secret ota_password` when both were `CHANGE-ME`.
- **Files modified:** `analyze/firmware/secrets.example.yaml`
- **Committed in:** `f60720e`

**2. [Rule 2 - Missing critical] Command after a failed backend start**
- **Found during:** Task 2 (design of `FanMeter::command`)
- **Issue:** if `start()` fails, the switch timer does not exist, so a queued `Q` segment would never end.
- **Fix:** `FanMeter::command` runs the abort fail-safe and logs a warning when the backend is not running.
- **Files modified:** `analyze/firmware/components/fan_meter/fan_meter.cpp`
- **Committed in:** `f60720e`

---

**Total deviations:** 2 auto-fixed (1 Rule 3, 1 Rule 2). **Impact:** none on scope; both inside the plan's files.

## Issues Encountered

- `make check` failed once on `internal/engine` `TestReplayMatchesEngine/pulse_tach` ("rpm frames: engine 252, replay 265") under full-suite parallel load; it passes alone. No Go file changed in this plan. Logged in `deferred-items.md` next to the 07-05 engine flake. `make test-cpp` passes (140 meter checks).
- ESPHome prints `'ota' password wastes significant flash and RAM; using 'encryption' instead is recommended`. The plan requires `ota: password: !secret ota_password` (T-07-10, ends OTA-without-password), so the warning stays.

## Known Stubs

None.

## Threat Flags

None beyond the plan's threat model (native API and OTA listen on the bench LAN, mitigated by the Noise key and OTA password from secrets). Unresolved plan assumptions stay open for the board: A4-PHY (first-boot PHY write, S4 asserts on the second boot) and A5-LEDC (11-bit depth, S5 reads the register).

## User Setup Required

Flashing is manual (D-03, D-08). Before 07-06 Task 1 the maintainer copies `analyze/firmware/secrets.example.yaml` to `secrets.yaml`, generates a per-board `api_key` with `openssl rand -base64 32` and runs `make analyze-firmware`; the README lists the USB and OTA commands. A real-secret build was not made here (only `ANALYZE_SECRETS=example`).

## Next Phase Readiness

- 07-06 can flash `analyze/firmware/build/firmware.factory.bin` (rebuilt from the committed YAMLs with the example secrets, so it carries placeholders and must be rebuilt with real secrets before flashing).
- 07-10 adds `meter-host.yaml` with its own complete `fan_meter` block and a `backend_host.cpp` defining `make_backend`; `fan_meter.cpp` already calls only that factory.
- 07-13 pins this build: `TestFirmwareConfig`, `TestPinDrift` (golden `pins-rev4.0b.golden`, `stock_ports` one), `TestBuildScript` and `--offline-check` on the `build.sh` interface.
- The toolchain cache (3.2 GB) is now present at `~/.cache/sil/analyze-firmware`, so later builds are offline.

## Self-Check: PASSED

- Created files exist: `__init__.py`, `fan_meter.h`, `fan_meter.cpp`, `backend_pcnt.cpp`, `meter-common.yaml`, `meter-c6.yaml`, `secrets.example.yaml`, `build.sh`, `analyze/README.md` (all FOUND by commit `f60720e` and `305f680`).
- Commits `a8984c7`, `f60720e`, `305f680` exist; `git rev-list --count ac58506..HEAD` = 3 before this SUMMARY.
- Acceptance criteria re-run on the final tree: verify blocks 1-3 PASS; `state_subscription_only`, `batch_delay: 0ms`, `reboot_timeout: 0s` once each; `power_save_mode: none` once; `use_pcnt: false` and `- multiply: 0.5` once each (xcheck:one-port1); forbidden-key grep prints nothing; `^fan_meter:` 1 in meter-c6.yaml and 0 in meter-common.yaml; `on_boot` 0; image string equals `fwbuild.Image`; `go.mod`/`go.sum` unchanged; `git status` shows only the planned paths.
