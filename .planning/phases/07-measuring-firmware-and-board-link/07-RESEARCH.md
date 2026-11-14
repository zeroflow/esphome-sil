# Phase 7: Measuring Firmware and Board Link - Research

**Researched:** 2026-11-14
**Domain:** ESP32-C6 (esp-idf) measuring firmware for ESPHome 2026.10.1, Go native API client, device-timed fan measurement runner
**Confidence:** HIGH for everything read from the pinned image, the ESP-IDF 5.5.6 sources and this repo; MEDIUM for runtime behaviour on the real board (compiled and config-checked here, not run on hardware, as instructed)

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

**Bench setup and target board**
- **D-01:** The bench is one Rev 4.0 B-Sample board on USB at the maintainer's desk, joined to the maintainer's IoT Wi-Fi network (a separate IoT subnet), which this dev host can reach. hil-rig is not used in this phase.
- **D-02:** Secrets: `analyze/firmware/secrets.yaml` is gitignored, and a committed `secrets.example.yaml` documents the keys (Wi-Fi SSID/PSK, API Noise key). Each board gets its own Noise key, passed to `sil fan-analyze` through `--key` or an env var. No real IP, SSID or key is committed.
- **D-03:** Flashing is manual. `make analyze-firmware` only builds, through the pinned ESPHome image. `analyze/README.md` documents the flash commands (first flash over USB, OTA afterwards). Flashing is not wrapped in a make target and is not part of `make check`.
- **D-04:** The board is addressed by `--device HOST:PORT` (and an env var, e.g. `SIL_BENCH_DEVICE`, for bench-gated tests). Bench-gated tests skip cleanly when it is unset.
- **D-05:** The measuring firmware targets **Rev 4.0 (ESP32-C6) only**. The planner amends MEAS-01..04 in REQUIREMENTS.md and the ROADMAP Phase 7/8 text from "Rev 3.3 / ESP32-S2" to "Rev 4.0 / ESP32-C6". The spike list changes the same way: "cold-cache ESP32-S2 build" becomes a cold-cache ESP32-C6 (esp-idf) build. A fan fit describes the fan, so Phase 8 calibration on Rev 4.0 stays valid; the recording header carries the board id and revision. — **Reversibility:** costly — firmware pin table, PCNT/ledc details and the requirements text are C6-specific; adding Rev 3.3 later means a second pin package and an S2 build check.
- **D-06:** The pin table comes from the Rev 4.0 hardware package (`../wifi-fancontroller`, branch `claude/feature-rev-4-0-network-modes`, `hardware-rev-4.0-base.yaml`): `ledc` at 25 kHz on GPIO0/6/14/19, tach `pulse_counter` on GPIO1/7/18/(4th per file) with `INPUT_PULLUP`-style config, `multiply: 0.5`, `update_interval: 1s`. The measuring firmware re-declares its own minimal pin table (ARCHITECTURE §8 pattern) and does not include the product package. A pin-drift test against that file runs when the file is present and is skipped otherwise. The B-sample product YAML (`fancontroller-rev4.0b-esp32c6.yaml`) is the reference for board/flash settings (4 MB, N4 module).
- **D-07:** Assumption A11 (30 rpm per pulse at ppr 2, 1 s window) is carried over. Rev 3.3 includes Rev 3.1's `pulse_counter` (`multiply: 0.5`, 1 s), and Rev 4.0 uses the same convention. Spike S1 confirms the real edge count per revolution on the C6 board.

**Bench operation**
- **D-08:** The agent runs spikes and recordings over the network from this host. The maintainer flashes by hand and does the physical steps (plug or unplug the fan, power cycle, watch the fan). Each physical step is a human checkpoint in the plan.

**Thinnest path to the first real recording (SC2)**
- **D-09:** The first recording is taken by a **minimal `NativeBoard`** behind the existing `measure.Board` seam (Noise dial, set duty, read device-stamped samples), plus a bare `sil fan-analyze run` with no preflight and no abort handling yet. The recording is real `rec_schema` 1 from day one. Hardening (SC3..SC5) grows this same code path; there is no throwaway capture tool.
- **D-10:** The first session runs the built-in Phase 6 `default` and `holdout` plans **unchanged**. Where they misfit a real fan is itself the SC2 finding. Plan changes come after the recording.
- **D-11:** The first session produces `07-FINDINGS.md`: the sample rate and format the board really delivers, real tach noise, repeatability, and every model or plan misfit, each with a decision (fix now / decimal phase / Phase 8). The raw real recordings are committed under `testdata/real/` as fit/verify/report regression fixtures. They must contain no secrets (device address or key). — **Reversibility:** costly — committed fixtures become test inputs; a later `rec_schema` bump needs a reader for them or a re-recording.
- **D-12:** Phase 6 review finding **G-WR-03** (quantised cmd duty drops `start_latency` and produces float-garbage metric names) is fixed in the thin path, **before** the first real recording is verified: roles and metric names come from the plan segment, not from the cmd duty. G-WR-01/02 and G-IN-01 (stop-duty rule) are revisited after the first real stop duty is fitted. G-IN-02..04 go into the hardening waves.

**Sequencing and sample flow (MEAS-03)**
- **D-13:** **Hybrid sequencing.** The host walks the plan. The device executes each timed primitive itself (step to X, ramp at rate R, hold) on device time, so duty edges carry no Wi-Fi jitter, and reports the device time at which each duty change took effect. This satisfies MEAS-03 ("runs step, start and stop sequences itself") without uploading whole plans. The current `Board` seam (`SetDuty` returns device time, `Hold`) may need a ramp primitive and/or a port argument; the planner extends it so `FakeBoard` and `NativeBoard` stay interchangeable (Phase 6 D-01). — **Reversibility:** costly — firmware entity/command surface, NativeBoard, FakeBoard and the runner all depend on the primitive set.
- **D-14:** Samples reach the host as **batched `text_sensor` lines**: each publish carries several records `seq,t_us,count[,applied_duty]` (for example 5 records of 100 ms per 500 ms publish). The batch size and sample period come from spike S2 (achievable rate under Wi-Fi load). The host orders and interprets by device time and seq, never by arrival time.
- **D-15:** **Gaps are recorded, never filled.** A seq hole stays a hole in the recording. Cumulative counts keep the mean over a gap correct. Above a gap limit (e.g. >2 % of samples, or any gap inside a step transient) the run is marked `measurement_invalid`. The exact limit is the planner's/researcher's call. No device ring buffer and no resend.
- **D-16:** **Instrument:** a custom component reads the PCNT hardware counter (cumulative, overflow-extended) and stamps it with `esp_timer` at each sample tick. A stock `pulse_counter` 1 s rpm channel stays alongside as the cross-check (MEAS-03). ISR edge timestamps (MEAS-07) are added only if spike S1 shows counts are not enough.
- **D-17:** **Duty resolution:** the host sends a float duty. The firmware applies it through `ledc` at its real bit depth (25 kHz on the C6) and reports the applied, quantised duty in the sample records and the duty-change acknowledgment. This feeds the G-WR-03 fix (D-12).

**Fail-safe, abort and preflight (MEAS-02, MEAS-06)**
- **D-18:** The fail-safe is exactly MEAS-02: all fans to 100 % on boot and when the API client disconnects, with no host attached and no flash writes. **No extra heartbeat or lease watchdog.** The maintainer's reasoning: the board is for measurement only and cools nothing, so 100 % is a defined bench state, not thermal protection. Aborting `run` (Ctrl-C, error) commands 100 % on all ports before it disconnects. The disconnect trigger then covers a crashed host.
- **D-19:** **Preflight** (`sil fan-analyze run`): at 100 % the chosen port must read within ±30 % of the base `fan.toml` max rpm (or 300..5000 rpm without `--base`), and every other port must read 0 over a ~3 s window. A failure is refused with `measurement_invalid` and the readings in the JSON error. The thresholds are flags.

### Claude's Discretion
- The spike list and pass criteria for MEAS-01 (S1 count fidelity under Wi-Fi load, S2 achievable sample/publish rate, cold-cache C6 build, fail-safe on boot/disconnect), within D-05/D-07/D-14/D-16.
- Entity names and command surface of the measuring firmware (number/button/text entities for primitives), and the sample-line grammar, within D-13/D-14/D-17.
- The native API client stays **Noise only** (ROADMAP SC5, MEAS-05). It extends `internal/apiclient` with hand-rolled messages whose IDs and fields are read from the pinned 2026.10.1 `api.proto` (ARCHITECTURE §7).
- How the ANLZ-07 host-firmware leg is built: for example a host build exposing the same entity surface with `sim_*` IO against `sil up`. It must exercise the same `NativeBoard` and runner code.
- Whether `rec_schema` 1 needs a bump after the first recording (expected per Phase 6 D-33), and plan timing changes, are decided in `07-FINDINGS.md`.

### Deferred Ideas (OUT OF SCOPE)
- Measuring firmware on hil-rig (supervisor serial bridge, isolated HIL network, flasher): possible later for unattended or remote runs.
- A Rev 3.3 (ESP32-S2) pin package for the measuring firmware: only if an S2 board must be measured.
- Host heartbeat/lease watchdog for the fail-safe: rejected for now (D-18). Reconsider only if the measuring firmware ever drives a load that needs cooling.
- Device ring buffer with resend of missing samples: rejected in favour of recording gaps (D-15).
- Parallel multi-port measurement: after single-port repeatability is proven.
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| MEAS-01 | Spikes on the real board: tach count fidelity under Wi-Fi load, achievable sample rate, cold-cache build, fail-safe behaviour (text to be amended to Rev 4.0 / C6, D-05) | Spike list S0..S6 with numeric pass criteria (Q9); cold-cache C6 build already measured here (Q5) |
| MEAS-02 | Measuring firmware sets all fans to 100 % on boot and on client disconnect, no host, no flash writes | Fail-safe design, trigger condition and flash-write audit (Q6) |
| MEAS-03 | Device runs step/start/stop sequences, delivers device-timestamped sequence-numbered counts, one stock `pulse_counter` as cross-check | PCNT coexistence (Q1), instrument and ledc (Q2), text_sensor delivery (Q3), hybrid sequencer and Board seam (Q8) |
| MEAS-04 | `make analyze-firmware` builds through the pinned image; one-time toolchain fetch, later builds offline | Measured cold build and offline rebuild, cache layout and build script design (Q5) |
| MEAS-05 | Go native API client (Noise only, answers pings, entities by name), contract-tested against the host firmware | api.proto IDs, golden bytes, keepalive facts (Q4); host-firmware contract leg (Q7) |
| MEAS-06 | `sil fan-analyze run` preflights, runs the campaign, writes a recording; abort leaves fans at 100 % | Preflight, abort path, gap rule, error codes (Q8, Q10, Pitfalls) |
| ANLZ-07 | Fitter recovers known parameters from synthetic fans measured through the sim (fake board and host firmware) | Host-firmware leg design, new `sim_bus` count mode, run-length caveat (Q7) |
</phase_requirements>

## Project Constraints (from CLAUDE.md)

From `.claude/CLAUDE.md` (esphome-sil) and the home-level `CLAUDE.md`; research did not recommend anything that contradicts them, with the one documented exception:

- **Locality:** everything runs on own hardware and own code; a vendor shutdown must not kill the pipeline. The C6 build needs a one-time toolchain download (accepted locality exception, ROADMAP gate); after that every build is offline (`--network none`, proven in Q5). No cloud service, no registry dependency in the firmware.
- **Tech stack:** simulator, CLI and web server in Go; no Python in the simulator. Product-repo tests may stay pytest (the existing `tests/` contract suite). Hand-rolled protobuf in Go, no new module.
- **ESPHome pinned 2026.10.1**, built via the `esphome/esphome:2026.10.1` image, pinned by digest as well as tag; sil never pulls the image.
- **Chip-agnostic sim layer:** the sim-bus protocol and `sim_bus` components stay chip-agnostic; the C6 specifics live only in `analyze/firmware/`. The only `components/sim_bus` change proposed is an additive `mode: count` sensor (Q7).
- **Consumer interface:** `0.x` semver; sim-bus protocol, web UI, `fan.toml` schema and Lua API are internal. The recording format `rec_schema` 1 is provisional until the first real recording (Phase 6 D-33).
- **License:** GPL-3.0 (new files follow the repo convention).
- **GSD workflow enforcement:** repo edits go through a GSD command (this phase is executed with `/gsd-execute-phase`).
- **Git and secrets (home CLAUDE.md, task brief):** the repo's `esphome-sil` is public on GitHub; never commit a device IP, SSID, key or MAC; branch model `main` <- PR <- `claude/main` <- `claude/feature-*`; do not flash or touch hardware during research; the maintainer flashes (D-03).
- **Conventions in force (from the code):** wall-clock lint (inject `clock.Clock`), apperr codes registered in `internal/apperr/codes.go`, JSON on stdout and slog on stderr, strict TOML with located errors, `gofmt`, `go vet` (including the `sil_e2e` and `sil_ui` tags), stdlib `testing`, no `testify`.

## Summary

Four findings change the plan before any code is written. **(1) The pin table in D-06 is the C-sample table, not the B-sample's.** The B-sample YAML imports `hardware-rev-4.0a.yaml`, whose ledc pins are GPIO1/0/7/6 (not inverted) and whose tach pins are GPIO18/14/20/19; `hardware-rev-4.0-base.yaml` is the C-sample pinout (ledc GPIO0/6/14/19 inverted, tach GPIO1/7/18/20). The sibling working tree is on a branch without any Rev 4.0 file, so a "skip when the file is absent" drift test would skip forever. **(2) ESPHome 2026.10.1 builds ESP32 with its own native ESP-IDF 5.5.6 toolchain, not PlatformIO.** I ran the cold C6 build through the pinned image: 372 s, 3.0 GB of cache under `/cache/idf`, and the offline rebuild (`--network none`) after a YAML change took 11 s. A prototype external component (4 PCNT units with `accum_count`, a 100 ms `esp_timer` sampler, `ledc` with an explicit channel, a stock `pulse_counter` on a shared pin, `api.connected: state_subscription_only` in `on_client_disconnected`) compiled offline with the cold cache. **(3) The existing `Board` seam (`SetDuty` then `Hold(d)`) cannot represent the samples that fall between the end of a dwell and the real effect of the next command**, because the reader requires time-ordered lines and the next cmd line carries its own time. The device must own dwell timing (a small lookahead queue), which is exactly D-13, so the thin path must already use a fused "run this segment" call. **(4) `board_unreachable` and `measurement_invalid` are not in `internal/apperr/codes.go`**, and `TestRegistryMatchesCallSites` fails on any unregistered or unused code.

The instrument design follows from verified facts. The C6 has 4 PCNT units with 2 channels each (`SOC_PCNT_UNITS_PER_GROUP 4`), so four custom count channels take every unit and a stock `pulse_counter` with the default `use_pcnt: true` would fail at runtime on the fifth. The stock cross-check therefore runs as `use_pcnt: false` (GPIO ISR counting, an independent mechanism) on the same pin (`allow_other_uses: true` on both uses). `ledc` at 25 kHz resolves to 11 bits (`max_duty` 2047, 0.049 % steps), so the "applied duty" is `round(d*2047)/2047`, which sits well inside the reader's `cmdDutyTol` of 0.005. ESPHome's API defaults would hurt sampling: `batch_delay` 100 ms delays and coalesces text-sensor states (the batch stores only entity and type, the message is encoded from the entity's current state at flush time), and `wifi.power_save_mode` defaults to LIGHT on ESP32. Set `batch_delay: 0ms` and `power_save_mode: none`.

**Primary recommendation:** Build one portable C++ core (sequencer, sample batcher, line formatter) shared by an ESP32-C6 backend (PCNT, `esp_timer`, `ledc`) and a host backend (sim_bus), put the pin table of `hardware-rev-4.0a.yaml` into the firmware after a human-confirmed S0 spike, give the Go side a fused `Board.Segment` call with one-segment lookahead and device-time acknowledgment, fix `recording.Spans()` so a span's `Duty` is the plan duty (D-12), and register the two missing error codes in the first wave.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Hardware pin table, ledc PWM, PCNT counting | Device firmware (C6) | — | Only the board sees the pins; pin table must match the B-sample hardware package |
| Sample clock and stamping (`esp_timer`) | Device firmware | — | Device time is the only time base (Pitfall 21); host arrival time is never used |
| Segment execution and dwell timing | Device firmware (sequencer) | Host runner (walks the plan, preloads next segment) | D-13 hybrid: edges on device time, plan walk on host |
| Fail-safe 100 % (boot, disconnect, abort) | Device firmware | Host (`run` sends 100 % on abort) | Must work with no host attached (MEAS-02) |
| Applied (quantised) duty | Device firmware | Host (records it in the cmd line) | Device knows its bit depth |
| Noise transport, entity lookup, pings | Go `internal/apiclient` | — | Hand-rolled client, Noise only |
| Plan walk, preflight, gap rule, abort handling | Go `measure` + `cli` | — | Host policy; no device logic |
| Recording format, spans, rate estimation | Go `recording`, `estimate` | — | Existing Phase 6 chain; one fix for plan-duty spans |
| Regression leg without hardware | Host firmware (`sil up` + sim_bus) | Go fake device (unit tests) | Same entity surface, same `NativeBoard` code |

## Standard Stack

### Core
| Library / Tool | Version | Purpose | Why Standard |
|----------------|---------|---------|--------------|
| ESPHome (pinned image) | 2026.10.1, digest `sha256:eab8cd6b4f51077c3883af4cedc058280ddc34a94f3b2ffee23e9d2cd5f1db64` | Firmware build, native ESP-IDF 5.5.6 toolchain for C6 | Project pin; `[VERIFIED: docker image inspect]` the image is present locally |
| ESP-IDF PCNT driver (`esp_driver_pcnt`) | IDF 5.5.6 | Hardware pulse counting with `accum_count` | What stock `pulse_counter` uses; `[VERIFIED: pulse_counter_sensor.cpp]` |
| ESP-IDF `esp_timer` | IDF 5.5.6 | Drift-free periodic sampler | `[VERIFIED: esp_timer.c: it->alarm += it->period]` |
| `github.com/flynn/noise` | v1.1.0 (already in go.mod) | Noise_NNpsk0 for the native API | Already proven by `internal/apiclient/probe.go` |
| Go stdlib, kong v1.17.0, go-toml/v2 v2.4.3, `go.yaml.in/yaml/v3` v3.0.6 | as in go.mod | CLI verb, strict plan TOML, YAML lint test | Existing; no new dependency |

### Supporting
| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `aioesphomeapi` (inside the pinned image) | image's own | Golden bytes and `MESSAGE_TYPE_TO_PROTO` cross-check; existing `tests/` pytest | Generate golden vectors once; contract smoke |
| `tests/cpp` stubs + `g++ -std=c++20 -Wall -Wextra -Werror` | host g++ 12.2.0 | Unit tests of the portable C++ core | `make test-cpp` pattern already exists |

### Alternatives Considered
| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| Hand-rolled protobuf in Go | `google.golang.org/protobuf` | New module; project policy prefers few modules and ARCHITECTURE §7 chose hand-rolled with golden tests |
| Stock `pulse_counter` `use_pcnt: true` cross-check | `use_pcnt: false` ISR cross-check | Product-identical path vs a free PCNT unit; with four custom channels only the ISR variant fits (Q1) |
| ESPHome `json:` for sample lines | Plain text CSV | `json` pulls ArduinoJson from a registry (needs network); CSV needs nothing |

**Installation:** none. No new package is added to Go, Python or the firmware. `[VERIFIED: go.mod read]`

**Version verification:** `docker image inspect ghcr.io/esphome/esphome:2026.10.1` returns the pinned digest; `go version` go1.27.3; `g++` 12.2.0; ESP-IDF 5.5.6 and tool versions come from the cold build log (`cmake@3.30.2`, `riscv32-esp-elf@esp-14.2.0_20260121`, `esp-rom-elfs@20260528`).

## Package Legitimacy Audit

No external package is added by this phase (Go modules unchanged, no PyPI/npm/crates dependency, no ESP component-registry dependency). The firmware deliberately avoids `json:` and any `cg.add_library()` so the build needs the toolchain download only. The legitimacy gate (`package-legitimacy check`) is therefore not applicable.

| Package | Registry | Age | Downloads | Source Repo | Verdict | Disposition |
|---------|----------|-----|-----------|-------------|---------|-------------|
| (none) | — | — | — | — | — | — |

**Packages removed due to [SLOP] verdict:** none
**Packages flagged as suspicious [SUS]:** none

The one-time toolchain fetch (IDF framework archive, three tool archives, a constraints file, pip packages for the IDF Python env) is the accepted locality exception (ROADMAP gate); it comes from ESPHome's own downloader, not from a dependency this repo declares.

## Architecture Patterns

### System Architecture Diagram

```
                        THIN PATH + HARDENING (real board)                    ANLZ-07 REGRESSION LEG (no board)
 plan (default|holdout|file)                                                  plan --> same Run / NativeBoard code
        |                                                                            |
        v                                                                            v
 sil fan-analyze run --device H:P --port N --plan P --out rec.ndjson  <-- (key via env SIL_BENCH_KEY / key file)
        |  preflight (100 %: chosen port in band, others 0)            sil up --config analyze/firmware/meter-host.yaml
        v                                                                            |
 measure.Run(plan) -- for segment i: Board.Segment(seg_i, next=seg_i+1) ----+        | Unix socket sim-bus
        |                                                                  |        v
        |      apiclient (Noise_NNpsk0, reader goroutine, ping answer)     |   host firmware (ESPHome host:)
        |         text cmd "Q,port,duty,dwell_ms" ----------------------> [ device ]  sim_bus output + sim_bus count sensor
        |         <---- event line: seg, effect t_us, applied duty --------|        |  (same fan_meter C++ core)
        |         <---- sample lines: seq,t_us,seg,n1..n4 (batched) -------|        v
        v                                                                  |   engine + model.Plant (known fan)
 recording.Writer: hdr, cmd(t=effect, duty=applied), samples (gaps kept)   |
        |                                                                  v
        v                                              ESP32-C6 firmware (fan_meter component)
 gap rule -> measurement_invalid or OK                  setup: ledc x4 at 100 %, PCNT x4 (accum_count), esp_timer 100 ms
        |                                               sequencer: FIFO(4) of (duty,dwell), one-shot esp_timer per switch
        v                                               fail-safe: boot, api.on_client_disconnected (no state subscriber left),
 fit / verify / report (Phase 6, unchanged except Span.Duty)        button/command "X", end of queue
```

### Recommended Project Structure
```
analyze/
├── README.md                         # build, first USB flash, OTA, secrets, bench procedure (no real IP/key)
└── firmware/
    ├── build.sh                      # docker run of the pinned image; network only while the cache is empty
    ├── secrets.example.yaml          # wifi_ssid, wifi_password, api_key, ota_password (secrets.yaml is already gitignored)
    ├── meter-common.yaml             # platform-neutral package: entities, scripts, api block, fail-safe wiring
    ├── meter-c6.yaml                 # esp32 (esp-idf), wifi, ledc x4, pins of hardware-rev-4.0a, stock pulse_counter x4
    ├── meter-host.yaml               # host:, sim_bus outputs/count sensors, for `sil up --config`
    ├── pins-rev4.0b.golden           # committed extract of the B-sample pin table + source ref + sha256
    ├── vectors/meter_lines.tsv       # sample/event line vectors read by the Go parser and the C++ core test
    └── components/fan_meter/
        ├── __init__.py               # codegen; include_builtin_idf_component("esp_driver_pcnt"/"esp_driver_ledc") on C6
        ├── meter_core.h              # portable: sequencer, batcher, line formatter, fail-safe (no ESPHome includes)
        ├── fan_meter.h / fan_meter.cpp
        └── backend_pcnt.cpp / backend_sim.cpp
internal/apiclient/                   # transport.go (noise frames), messages.go (hand-rolled protobuf), conn.go, probe.go
internal/analyze/measure/             # native.go (NativeBoard), lines.go (parser), gaps.go, preflight.go
internal/cli/analyze_run.go           # `sil fan-analyze run`
testdata/real/                        # committed real recordings (no address, no key, no MAC)
```

### Pattern 1: Portable core, thin backends
**What:** `meter_core.h` has no ESPHome or IDF include (the `sim_protocol.h` precedent). It owns the FIFO, the segment state machine, the batch buffer and the line formatter, and takes `now_us`, `set_duty(port, duty) -> applied` and `read_counts()` as callbacks. The C6 backend binds them to `esp_timer`, `ledc`/`ledc_get_duty` and `pcnt_unit_get_count`; the host backend binds them to `micros()`, the sim_bus output and an integrating count sensor.
**When to use:** always; it makes MEAS-02/03 logic testable with `make test-cpp` and makes the ANLZ-07 leg exercise the same sequencer.
**Example:**
```cpp
// Source: this research; prototype compiled offline against ESP-IDF 5.5.6 on esp32-c6-devkitm-1
// per-unit setup, one unit per tach port (4 of the 4 units on the C6)
pcnt_unit_config_t uc = {.low_limit = INT16_MIN, .high_limit = INT16_MAX, .flags = {.accum_count = true}};
pcnt_new_unit(&uc, &u);
pcnt_chan_config_t cc = {.edge_gpio_num = (gpio_num_t) pin->get_pin(), .level_gpio_num = GPIO_NUM_NC};
pcnt_new_channel(u, &cc, &ch);
pcnt_channel_set_edge_action(ch, PCNT_CHANNEL_EDGE_ACTION_INCREASE, PCNT_CHANNEL_EDGE_ACTION_HOLD); // rising only = stock default
pcnt_glitch_filter_config_t fc = {.max_glitch_ns = std::min<uint32_t>(13000u, max_ns)};              // uint32_t is unsigned long on riscv32
pcnt_unit_set_glitch_filter(u, &fc);
pcnt_unit_add_watch_point(u, INT16_MIN); pcnt_unit_add_watch_point(u, INT16_MAX);
pcnt_unit_enable(u); pcnt_unit_clear_count(u); pcnt_unit_start(u);
// sampler: esp_timer periodic 100000 us, ESP_TIMER_TASK dispatch; callback reads
//   t = esp_timer_get_time(); pcnt_unit_get_count(u_i, &n_i) for i in 0..3   (get_count is ISR-safe, spinlocked)
```

### Pattern 2: Fused segment call with one-segment lookahead (Board seam)
**What:** replace `SetDuty` + `Hold(d)` by one call that executes a plan segment on device time and returns what happened. See Q8.
**When to use:** from the thin path on (D-09 forbids a throwaway capture path).

### Pattern 3: Device-time acknowledgment, loss-tolerant segment index
Every sample record carries the segment index currently in force, so a lost event line never makes the host guess segment boundaries; the event line gives the exact effect time and the applied duty.

### Anti-Patterns to Avoid
- **The product `fan:` platform in the measuring firmware.** `RESTORE_DEFAULT_ON` and `speed_count: 100` write preferences and quantise to 1 %. Use `output` + own entities.
- **Counting with the stock `pulse_counter` (`use_pcnt: true`) next to four custom units.** `pcnt_new_unit` returns no free unit at runtime; config validation does not catch it.
- **Using host arrival time anywhere.** Order and interpret by device time and `seq`.
- **Putting the Noise key or device address in argv defaults, logs, recordings or fixtures.**

## Research Findings (the ten open questions)

### Q1. PCNT on ESP32-C6 and how the stock cross-check coexists
- **Hardware:** `SOC_PCNT_GROUPS 1U`, `SOC_PCNT_UNITS_PER_GROUP 4`, `SOC_PCNT_CHANNELS_PER_UNIT 2`, `SOC_PCNT_THRES_POINT_PER_UNIT 2` `[VERIFIED: ESP-IDF 5.5.6 components/soc/esp32c6/include/soc/soc_caps.h:312-318]`.
- **Overflow:** the hardware counter wraps at the watch limits; with `flags.accum_count = 1` the driver installs the PCNT ISR (`to_install_isr = (config->flags.accum_count == 1)`) and `pcnt_unit_get_count` returns `hw + accum_value`, ISR-safe under a spinlock `[VERIFIED: esp_driver_pcnt/src/pulse_cnt.c:252, :504-526]`. With limits ±32767 and a 1800 rpm fan (60 pulses/s) the hardware counter wraps every ~9 min, so `accum_count` is required for the 20 min default plan. This is exactly what stock uses (`low_limit = INT16_MIN`, `high_limit = INT16_MAX`, `accum_count = true`, watch points on both limits) `[VERIFIED: pulse_counter_sensor.cpp in the pinned image]`.
- **Glitch filter:** `max_glitch_ns = min(filter_us*1000, PCNT_LL_MAX_GLITCH_WIDTH*1000/apb_MHz)`; the stock default `internal_filter` is 13 us and the hardware path is capped at 13 us (`validate_internal_filter`) `[VERIFIED: pulse_counter/sensor.py]`. Use the same value in the custom component so it sees what the product sees.
- **Stock allocation:** each stock `HwPulseCounterStorage` creates its own unit with one channel (`pcnt_new_unit`, `pcnt_new_channel`) and `use_pcnt` defaults to `True` on ESP32 (`cv.SplitDefault(CONF_USE_PCNT, esp32=True)`) `[VERIFIED]`. A fifth unit fails: `pcnt_new_unit` documents `ESP_ERR_NOT_FOUND` when no free unit is available `[CITED: docs.espressif.com/projects/esp-idf/en/v5.4.3/esp32c6/api-reference/peripherals/pcnt.html]`, and the stock sensor then calls `mark_failed()`.
- **Recommendation (R1):** the custom component owns all four units (one per port, rising edge increment, falling hold, 13 us filter). The MEAS-03 cross-check is stock `pulse_counter` with `use_pcnt: false` (`BasicPulseCounterStorage`: GPIO ISR counting, `multiply: 0.5`, `update_interval: 1s`) on each tach pin; both uses of a pin carry `allow_other_uses: true` (ESPHome refuses a shared pin otherwise, and refuses the flag on a pin used once: observed `Pin 14 incorrectly sets allow_other_uses: true`). This compares two independent mechanisms (hardware counter vs interrupt) on the same edges and costs no PCNT unit. Put the stock sensor on all four pins (cheap, and the port under test is chosen at run time).
- **Caveat to record in the report:** the stock ISR variant is not the path the product runs (product default is hardware PCNT). Their 1 s arithmetic is identical (`60000*raw/interval`, then `multiply: 0.5`, i.e. 30 rpm per pulse per 1 s window, A11 `[VERIFIED: pulse_counter_sensor.cpp update()]`).
- **Rejected:** sharing one unit between the custom reader and a stock sensor (the stock storage handle is a protected member; no clean access), taking one port's unit for the stock channel (loses 100 ms counts on that port), software counting for the instrument (ISR latency, MEAS-07 territory).
- **Runtime coexistence of ISR and PCNT on one pad is compiled and config-validated here but not run** (`[ASSUMED]` A8, settled by spike S1).

### Q2. Custom component, stamping, ledc depth and read-back
- **Sampler:** `esp_timer_create` with `ESP_TIMER_TASK` dispatch and `esp_timer_start_periodic(100000)`. Periodic timers re-arm with `it->alarm += it->period` (no drift) unless events were skipped `[VERIFIED: esp_timer.c:500-508]`. Stamp inside the callback: `t = esp_timer_get_time()` immediately followed by the four `pcnt_unit_get_count` calls. The main loop (default 16 ms interval, `[VERIFIED: core/application.h]`) only drains the queue and publishes; a late loop costs latency, not accuracy.
- **Build wiring:** `include_builtin_idf_component("esp_driver_pcnt")` (and `esp_driver_ledc` if the component touches `ledc_*` directly) in `to_code`, as stock does. `uint32_t` is `unsigned long` on this toolchain: `std::min(13000u, max_ns)` failed to compile, `std::min<uint32_t>(...)` works.
- **ledc depth:** ESPHome's `ledc_bit_depth_for_frequency` picks the highest `i` (from `LEDC_TIMER_BIT_MAX - 1` down) with `min_frequency <= f <= 80e6/2^i`. For 25 kHz that is **11 bits**, `max_duty = 2047`, step 0.0489 % (ran the loop on the logic read from `ledc_output.cpp:74-89`; `SOC_LEDC_TIMER_BIT_WIDTH (20)` and `SOC_LEDC_CHANNEL_NUM (6)` on the C6 `[VERIFIED: soc_caps.h]`). `write_state` rounds: `duty_rounded = roundf(state * max_duty)`; `duty == max_duty` calls `ledc_stop(..., 1)` and `duty == 0` calls `ledc_stop(..., 0)`, so **at 0 % and 100 % the pin has no PWM edges** `[VERIFIED: ledc_output.cpp]`. The IDF auto clock then must be the 80 MHz PLL divider (XTAL 40 MHz cannot give a divider >= 1 at 25 kHz x 2048); that clock choice is derived from reading, not run (`[ASSUMED]` A5, settled by spike S5 with `ledc_get_freq`).
- **Applied duty:** `applied = round(d * 2047) / 2047` computed from the float32 the API delivers. Read-back for the spike: `ledc_get_duty(LEDC_LOW_SPEED_MODE, channel)` and `ledc_get_freq(LEDC_LOW_SPEED_MODE, timer)` (both compiled in the prototype). The stock `ledc` output's channel is `next_ledc_channel++` unless `channel:` is given; declare `channel: 0..3` explicitly so the component knows it. The output also applies `inverted` itself; the B-sample table has no `inverted`.
- **Stop-at-0 behaviour:** `fan_meter` must write through the stock `output` (not raw `ledc_*`) so the measured path equals the product's `ledc` path.

### Q3. Device-stamped sample delivery over the native API
- **No length limit:** `TextSensor::publish_state` stores the string and always notifies (no value dedup) `[VERIFIED: text_sensor.cpp:21-47]`; `TextSensorStateResponse.state` has no `max_data_length` (`fixed32 key = 1; string state = 2; bool missing_state = 3`) `[VERIFIED: api.proto]`. The single-message path accepts up to `uint16` max for the first message of a batch, and `MAX_MESSAGE_SIZE` is 32768 on ESP32 `[VERIFIED: api_connection.cpp:2530, api_frame_helper.h:31]`. Keep a line under ~1.2 KB (`MAX_BATCH_PACKET_SIZE = 1390`) so it never competes with a batch; 5 records of ~45 bytes is ~230 bytes.
- **Immediate vs deferred:** `should_send_immediately_` is true only when `should_try_send_immediately && get_batch_delay_ms_() == 0`; the default `batch_delay` is `100ms` `[VERIFIED: api_connection.h:848-857, api/__init__.py:153]`. Deferred items are stored as `(entity, message_type)` only and `add_item` drops a duplicate (`return; // Already queued`); the message is encoded from the entity's **current** state at flush time `[VERIFIED: api_connection.h:700-713, api_connection.cpp:2459]`. So with defaults, two publishes of the same text sensor inside one flush send only the latest state. **Set `api: batch_delay: 0ms`** (compiled in the prototype), and publish no faster than ~5 per second per entity.
- **Under back-pressure:** when the TCP buffer is full, immediate sends fall back to the deferred path (coalescing: the lost publishes are whole batches, a seq hole of N records). Encoded frames that were already produced are queued in `APIOverflowBuffer`, bounded by `API_MAX_SEND_QUEUE` (esp32 default 8); exceeding it **fails the connection**, which triggers the fail-safe `[VERIFIED: api_overflow_buffer.h, api/__init__.py:438-447]`. Conclusion: loss mode is "whole batch missing", recorded as a gap (D-15); a worse mode is a disconnect, which aborts the run safely.
- **Publish rate:** no hard limit exists in the code; the practical bound is the 16 ms main loop and Wi-Fi tail latency. Recommended start: sample 100 ms, publish every 500 ms (5 records), settled by spike S2 against {50,100,200 ms} x {200,500,1000 ms}.
- **Wi-Fi settings:** `power_save_mode` defaults to `light` on esp32 `[VERIFIED: wifi/__init__.py:518-525]`; set `none`. `api.reboot_timeout` default is `15min` (reboots a device with no client) `[VERIFIED: api/__init__.py:152]`; set `0s` for the bench so an idle board does not reboot mid-session (a reboot is safe, 100 % on boot, but resets counts and the time base).
- **Optional loss insurance (not required by D-15):** overlap the last record of the previous publish into the next one; the host dedups by `seq`. This is not a resend and needs no request, but it is a one-record ring buffer, so it is listed as an open question rather than recommended.

### Q4. Native API IDs, fields, and what `probe.go` already has
`[VERIFIED: api.proto in the pinned image; IDs cross-checked against aioesphomeapi's MESSAGE_TYPE_TO_PROTO in the same image]`

| Message | ID | Fields used |
|---------|----|-------------|
| HelloRequest / HelloResponse | 1 / 2 | req: `client_info`=1, `api_version_major`=2, `api_version_minor`=3. resp: major=1, minor=2, `server_info`=3, `name`=4. Server reports 1.19 (`api_connection.cpp:1911-1912`) |
| DisconnectRequest / Response | 5 / 6 | req optional `reason`=1 |
| PingRequest / PingResponse | 7 / 8 | empty |
| DeviceInfoRequest / Response | 9 / 10 | resp: `name`=2, `mac_address`=3, `esphome_version`=4, `compilation_time`=5, `model`=6, `friendly_name`=13 |
| ListEntitiesRequest | 11 | empty |
| ListEntitiesDoneResponse | 19 | empty |
| ListEntitiesSensorResponse | 16 | `object_id`=1, `key`=2 (fixed32), `name`=3, `unit_of_measurement`=6 |
| ListEntitiesSwitchResponse | 17 | same first three |
| ListEntitiesTextSensorResponse | 18 | same first three |
| ListEntitiesNumberResponse | 49 | `key`=2, `name`=3, `min_value`=6, `max_value`=7, `step`=8 (floats) |
| ListEntitiesButtonResponse | 61 | same first three |
| ListEntitiesTextResponse | 97 | `key`=2, `name`=3, `min_length`=8, `max_length`=9 |
| SubscribeStatesRequest | 20 | empty |
| SensorStateResponse | 25 | `key`=1 fixed32, `state`=2 float, `missing_state`=3 |
| SwitchStateResponse | 26 | key=1, state=2 bool, missing_state=4 |
| TextSensorStateResponse | 27 | key=1, `state`=2 string, missing_state=3 |
| SwitchCommandRequest | 33 | key=1, state=2 |
| NumberStateResponse / NumberCommandRequest | 50 / 51 | key=1, state=2 float (+ missing_state=3 on the state) |
| ButtonCommandRequest | 62 | key=1 |
| TextStateResponse / TextCommandRequest | 98 / 99 | key=1, state=2 string |

Golden bytes generated from the image's generated protobuf code (key `0x12345678`): NumberCommand state 0.5 = `0d78563412150000003f`; ButtonCommand = `0d78563412`; TextCommand "Q,1,0.5,6000" = `0d78563412120c512c312c302e352c36303030`; TextSensorState "abc" = `0d785634121203616263`; SensorState 1234.0 = `0d785634121500409a44`; SubscribeStatesRequest = empty payload. Use these as the first golden vectors; add more by running the same one-liner in the image.

- **No login step:** `on_hello_request` only sends the HelloResponse; `AuthenticationRequest` (id 3) is `deprecated`. After Hello the client may send DeviceInfo/ListEntities directly `[VERIFIED: api_connection.cpp:2135, api.proto]`.
- **Entities by name:** the match key is the `name` of the ListEntities response; `key` is `fnv1` of the object id (`entity->get_object_id_hash()`). Never hard-code a key; refuse a firmware whose names are missing with a clear error.
- **Keepalive:** `KEEPALIVE_TIMEOUT_MS = 60000`; after 60 s without traffic from the client the device sends `PingRequest`, and disconnects when the client stays silent for `KEEPALIVE_DISCONNECT_TIMEOUT = (KEEPALIVE_TIMEOUT_MS * 5) / 2` = 150 s `[VERIFIED: api_connection.h:55, api_connection.cpp:73, :349-376]`. Only authenticated client traffic resets the timer. The client must answer `PingRequest` with `PingResponse` and `DisconnectRequest` with `DisconnectResponse` (both parties then close).
- **`probe.go` reuse:** the Noise handshake (`flynn/noise`, prologue `NoiseAPIInit\x00\x00`, `Noise_NNpsk0`), `frame`/`readFrame`, `uvarint`, the varint/length-delimited/fixed field skipping in `parseHelloResponse`, `Probe`'s deadline/cancel pattern with the injected `clock.Clock`, and the `ProbeError` kinds (`plaintext_api`, `handshake_rejected`). Split per ARCHITECTURE §7: `transport.go` (handshake, encrypted frame read/write, nonces), `messages.go` (encode/decode for the table above, fixed32/float handling), `conn.go` (one reader goroutine, write mutex, ping/disconnect handlers, request/response and state fan-out channels). `probe.go` keeps `Probe` as a thin user of the new transport; its tests stay green.
- **Gaps in `probe.go`:** it reads only varint/length-delimited/fixed fields in HelloResponse and has no write mutex, no long-lived reader, no keepalive. All three are new.

### Q5. Cold-cache C6 build through the pinned image (measured)
- **Toolchain:** ESP32 defaults to the native ESP-IDF toolchain (`cv.resolve_toolchain("ESP32", _TOOLCHAINS, Toolchain.ESP_IDF)`); the PlatformIO toolchain is deprecated and "will be removed in ESPHome 2027.2.0" `[VERIFIED: esp32/__init__.py:1292, :1633-1637]`. Recommended IDF is 5.5.6. The ARCHITECTURE/STACK wording about PlatformIO/espressif32 for this build is outdated.
- **Cache location:** the image entrypoint exports `ESPHOME_ESP_IDF_PREFIX="$(dirname "${pio_cache_base}")/idf"` when `/cache` is mounted, and `ESPHOME_BUILD_PATH=/build` when `/build` is mounted `[VERIFIED: /entrypoint.sh in the pinned image]`. So bind-mount a persistent directory at `/cache` and another at `/build`, exactly as `internal/fwbuild/fwbuild.go` does (`--user uid:gid`, `-e HOME=/cache/home`, `-e ESPHOME_DATA_DIR=/build/data`, `-e ESPHOME_NOGITIGNORE=1`).
- **Measured run (this session, dummy credentials, scratch directories outside the repo):**

| Step | Result |
|------|--------|
| Cold build, network on | exit 0 in **372 s**; "Downloading ESP-IDF 5.5.6 framework", "Downloading 3 ESP-IDF tool archive(s): cmake@3.30.2, riscv32-esp-elf@esp-14.2.0_20260121, esp-rom-elfs@20260528", "Downloading constraints file for ESP-IDF 5.5" |
| Cache afterwards | `/cache/idf` **3.0 GB** (tools 2.2 GB, frameworks 545 MB, penvs 73 MB, ccache 48 MB, component_mirror 3.6 MB); `/build` 320 MB |
| Firmware size | flash 836,872 bytes of 1,835,008 (4 MB layout) for the probe; RAM 31.5 % |
| Offline rebuild after a YAML change (`--network none`, `text_sensor` added) | exit 0 in **11 s** |
| Prototype with the custom PCNT/ledc component, `--network none` | first attempt failed only on my C++ type error; second exit 0 in 5 s; flash 846,730 bytes |

- **Mechanism for `make analyze-firmware`:** `analyze/firmware/build.sh` runs the pinned image (by tag and digest, `--pull=never` semantics like `fwbuild`) with `/cache` = `$XDG_CACHE_HOME/sil/analyze-firmware/cache` and `/build` = `.../build`. Network is `bridge` only while `<cache>/idf/frameworks` is absent (print "one-time toolchain fetch, needs network, ~3 GB, ~6 min"), `none` otherwise. Output `firmware.factory.bin` / `firmware.ota.bin` is copied to `analyze/firmware/build/` (`build/` is already gitignored). Keep it out of `make check`.
- **Offline proof (SC3):** a documented opt-in check (`make analyze-firmware-offline-check`, docker, not in `check`) that rebuilds with `--network none` after touching the YAML and asserts exit 0. Do not use `--network none` for the first build.
- **Not verified:** exact download hosts (not enumerated), behaviour when only part of the cache exists.

### Q6. Fail-safe on boot and on API disconnect, without flash writes
- **Boot:** `fan_meter::setup()` runs at `setup_priority::HARDWARE - 1` (after the ledc outputs, whose priority is `HARDWARE`) and writes `1.0` to all four outputs; an `esphome: on_boot` priority-600 step repeats it. Before ESPHome's `setup()` the pin is a floating GPIO; whether the fan runs at full speed then is `[ASSUMED]` A3 (Intel 4-wire behaviour), checked by spike S4 with the maintainer watching.
- **Disconnect:** `api: on_client_disconnected` fires for **every** removed connection, including an unauthenticated stray (`remove_client_` runs the trigger regardless of `was_authenticated`), and `api.connected` is true while `api_connection_count_ != 0`. Use the condition `not: api.connected: {state_subscription_only: true}` so the trigger acts only when no client with a state subscription remains `[VERIFIED: api_server.cpp:244-300, :756-763; api_server.h:414-417; compiled in the prototype]`. Consequence for the bench: no Home Assistant or other state subscriber may be attached to the board, or a host crash will not fail safe.
- **Worst-case latency:** a killed host process closes the socket (FIN/RST, immediate); a silently dead link is found by keepalive within 60 s + 150 s `[VERIFIED]`. D-18 accepts this. An optional `wifi: on_disconnect` fail-safe would cover a lost Wi-Fi link immediately; it is a cheap addition but goes beyond MEAS-02, so it is an open question.
- **Abort:** `fan_meter.failsafe()` clears the FIFO, cancels the pending switch timer, writes 1.0 to all outputs, and publishes an event line. The host `run` sends the `X` command (or the all-fans-100 % button) from a deferred cleanup on every exit path, using a fresh short-deadline context (the cancelled one cannot carry it), then closes with `DisconnectRequest`.
- **No flash writes:** nothing in the firmware calls `pref.save()`: no `fan:` platform, `restore_value: false` on every template number/text, no `globals` with `restore_value`, no `fast_connect`, no `improv_serial`, no `captive_portal`. The only stock savers are `WiFiComponent::save_wifi_sta` (improv/provisioning), the fast-connect pref (disabled by default) and the API noise key (saved only via a provisioning request; the key comes from YAML) `[VERIFIED: wifi_component.cpp:1202-1208, :2420-2437; api_server.cpp:667]`. `ESP32Preferences::sync` writes only changed pending items and logs `Writing %d items: %d cached, %d written, %d failed` at DEBUG. Evidence for SC3: run with `logger: level: DEBUG` through boot, a run and a disconnect and assert `0 written`/no such line. A first-boot IDF PHY calibration write to NVS is possible and outside ESPHome's control (`[ASSUMED]` A4), so test on the second boot.
- **Test for the config:** a Go test parses `meter-*.yaml` with `go.yaml.in/yaml/v3` and asserts: no `fan:` key, no `restore_value: true`, no `restore_mode`, an `on_client_disconnected` block with the `state_subscription_only` condition, `batch_delay: 0ms`, `power_save_mode: none`.

### Q7. ANLZ-07 host-firmware leg
- **What exists:** `sil up --config <yaml>` accepts any firmware YAML (`UpCmd.Config`); `fwbuild.LintConfig` bans `wifi`, `ledc`, `pulse_counter`, `esp32`, `ota`, `json`, `i2c` and requires the injected identity (`sil_name`, `sil_mac`, `sil_port` substitutions, key via `SIL_API_KEY`) `[VERIFIED: fwbuild/lint.go:42-62, examples/rev33.yaml]`. `sil status` returns the instance key (`st["api"]["key"]`, used by `tests/silbench.py`), so a test can dial its own firmware.
- **Gap:** sim_bus carries `portN.rpm` as a pulse-quantised rate (whole pulses per 50 ms `model.FrameStep`, 600 rpm per pulse at ppr 2), and the host `SimSensor` only publishes a 1 s mean `[VERIFIED: engine.go sendRPM comment, sim_sensor.h, model/plant.go:51]`. There is no cumulative count on the host build.
- **Recommendation:** add `mode: count` to `components/sim_bus/sensor.py` (`SimCountSensor : SimChild, Component`) that integrates the pushed rate over `micros()`: `n = floor(sum(rate_rpm * ppr / 60 * dt))` with `ppr` a config key (2). Frame values are constant within a 50 ms step, so the integral is exact up to arrival jitter (sub-pulse at these rates). `fan_meter`'s host backend consumes it through the same `CountSource` interface the PCNT backend implements; outputs are the existing `sim_bus` `output` ids. Entities, sequencer, line formats are identical because they come from `meter-common.yaml` and `meter_core.h`. Alternative if jitter hurts recovery: a new `portN.pulses` bus channel carrying `Plant.Pulses()` exactly (additive channel, protocol stays version 1, but touches engine, PROTOCOL.md and vectors); not recommended for Phase 7.
- **Cost:** the host runs in real time (no time factor in v0.2.0, `[VERIFIED: PROJECT.md:47]`). The `default` plan is 1205 s, so the full recovery run is ~21 min plus the host build; `make e2e` has a 30 min timeout. Run the full plan once in an opt-in long target and keep the contract test (entities by name, a short plan file, ping survival over >65 s idle, disconnect fail-safe) short.
- **Bands:** the Phase 6 recovery bands were calibrated on `FakeBoard` (D-34: regression only). A host-leg run adds arrival jitter and an untested count integrator, so the first run decides whether the existing bands apply; do not tighten anything for it. `[ASSUMED]` that they hold.

### Q8. Board seam extension (D-13) and the G-WR-03 fix (D-12)
- **Why the current seam is not enough:** `Run` calls `SetDuty` then `Hold(dwell)` per segment. A host-timed real board returns the dwell's samples, then the next `SetDuty` takes effect later by the link latency; the samples in that overshoot belong to the previous span (the reader's `Spans` ends a span at the next cmd time, `checkTime` forbids a line earlier than the previous line) but `Hold` already returned. They would be dropped and counted as seq gaps, or would have to be written out of order. Device-owned dwell timing removes the overshoot: the next effect time is exactly `effect_i + dwell_i` on device time.
- **Recommended interface (planner may refine):**
```go
type SegmentSpec struct { Duty float64; Dwell time.Duration }
type Effect struct { T time.Duration; Applied float64 } // device time the duty took effect; quantised duty as applied
// Segment executes seg on device time and returns when its dwell has fully elapsed on the device, with
// every sample taken in (effect, effect+dwell]. next, when non-nil, lets the board arrange the switch on device time.
Segment(ctx context.Context, seg SegmentSpec, next *SegmentSpec) (Effect, []recording.Sample, error)
```
`Run` writes `Cmd{Seg: i, T: eff.T.Microseconds(), Duty: eff.Applied}`, then the samples. `FakeBoard.Segment` is its current `SetDuty` + `Hold` in one method and returns `Applied = seg.Duty` (it has no quantiser; optionally add the 11-bit quantiser to FakeBoard to exercise D-17). A port argument is not needed: a board value is built for one port and `Info().Port` already carries it. A ramp primitive is not needed: both built-in plans express ramps as 1 % stairs of 6 s segments, and the plan format has no ramp role.
- **Tests that change:** `TestRunUsesOnlyTheBoardInterface` pins the exact lines and calls (`info,set 0,hold 100ms,...`) and `scriptBoard`; both are rewritten for `Segment`. `TestRunnerNamesNoBoardImplementation` stays (NativeBoard lives in `native.go`, not `measure.go`).
- **Device side:** command text entity `Q,<port>,<duty>,<dwell_ms>` appends to a FIFO of 4; if idle it starts now; on each dwell end a one-shot `esp_timer` fires at the absolute target time (set from the previous effect time, so no accumulation), applies the next entry, stamps `t`, publishes the event. An empty queue at a dwell end sets 100 % and publishes `end`. `X` and the disconnect trigger clear everything.
- **G-WR-03 fix (D-12):** the cheapest correct place is the source: make `recording.Recording.Spans()` set `Span.Duty = seg.Duty` (plan duty, `recording.go:545` currently uses `c.Duty`) and add `Span.CmdDuty = c.Duty`. `Script()` already uses `Cmd.Duty` for the replay, so the model sees the applied duty while every consumer (names `steady_*`, `t90_*`, the `Duty == 0` test at `metrics.go:116`, `fit/curves.go:56,59,169,320,331` map keys, `report.go:354,359`) uses the plan grid. Add a test that quantises every cmd duty to 1/2047 in a Phase 6 fixture and asserts the verdict has the same metric names and the same count (36) as the unquantised one.
- **`Info()`:** `NativeBoard.Info()` needs the sample period from the firmware, so the firmware publishes an info text (`proto=1;sample_ms=100;ports=4;ledc_bits=11;fw=...`) read at connect and refused when `proto` differs. `ESPHome` comes from DeviceInfo `esphome_version`, `Date` from the injected clock, `Board` from `--board-id` (default `wifi-fancontroller-rev4.0b`), never the device name (it can carry a MAC suffix).

### Q9. Spike design (MEAS-01), run by the agent, physical steps as human checkpoints
Firmware for the spikes is the thin version of the real firmware (it grows into MEAS-02/03), not a throwaway.

| ID | Question | Procedure | Pass criteria (decides) |
|----|----------|-----------|--------------------------|
| S0 | Is the pin table right for this board, and is ppr 2? | HUMAN: flash spike firmware (first USB flash), plug the Arctic P12 into port 1. Agent: 100 %, read the 4 counts for 30 s; HUMAN moves the fan to ports 2, 3, 4 in turn (optional) | counts only on the connected port; rpm in 1800 +/- 15 % (datasheet 1800 rpm; a ppr of 1 or 4 would read 2x or 0.5x). Else the B-sample table (4.0a) is wrong for this board: stop and amend D-06 |
| S1 | Count fidelity under Wi-Fi load, and PWM crosstalk | (a) 100 % idle 120 s; (b) the same with 3 extra read-only API clients subscribed to the sample stream plus a ping flood to the board for 120 s (these extra subscribers defeat the fail-safe, so they are gone again before S4); (c) HUMAN unplugs the fan, duty 0/0.2/0.5/0.8/1.0, 30 s each; (d) fan plugged, duty 0.2 and 0.5, 60 s | (a)/(b): custom PCNT and stock ISR totals agree within 2 pulses per 60 s; per-10 s window counts under load stay within 2 pulses of the idle windows; no negative step in `n`. (c): 0 counts at every duty, else it is a product finding and the case for MEAS-07 / a plausibility gate. (d): PCNT vs ISR within 2 pulses |
| S2 | Achievable sample and publish rate | Sample {50,100,200} ms x publish {200,500,1000} ms, 10 min each idle, then 10 min with the load of S1(b) | 0 seq holes idle; <= 2 % holes under load; arrival latency p99 (host receive minus device `t_us` after offset estimation) <= 500 ms; device sample spacing within +/- 1 ms of nominal for p99 (the timer, independent of Wi-Fi). Choose the largest batch meeting these |
| S3 | Cold-cache C6 build and offline rebuild | `make analyze-firmware` on an empty cache, then network off and touch the YAML, rebuild | Already measured here (372 s, 3.0 GB, offline 11 s); the spike repeats it in the repo path and records numbers. Pass: offline rebuild exits 0 |
| S4 | Fail-safe: boot, disconnect, flash writes | (a) HUMAN power-cycles with the fan at a low duty beforehand; (b) `kill -9` the client mid-hold at 0.2; (c) graceful `X`; (d) HUMAN cuts the link between host and board (unplug the host's ethernet or switch the AP off) to time the keepalive path; DEBUG log across all of it | (a) rpm back to >= 90 % of S0's 100 % reading within 15 s of boot; (b) within 3 s; (c) within 2 s; (d) within 155 s, recorded; log shows no `written > 0` on the second and later boots |
| S5 | ledc depth, frequency, applied duty | read back `ledc_get_duty` / `ledc_get_freq` through a diagnostic event for d in {0, 0.01, 0.35, 0.5, 0.999, 1} | applied == `round(d*2047)/2047` (or the observed bit depth, written into the info text); frequency within 1 % of 25 kHz; duty-register values reported verbatim in `07-SPIKES.md` |
| S6 | Command latency and switch jitter | 200 `Q` commands with 6 s dwell; compare host send time, device effect time, ack arrival | effect time of segment k+1 minus segment k equals the dwell +/- 1 ms (device-owned); host-to-effect latency p99 recorded (it sizes the lookahead and the stale-stream timeout) |

Record everything in `07-SPIKES.md` (SC1) with raw logs scrubbed of the address, key and MAC. S3 can be done before the board is flashed; S0 gates S1, S2, S4, S5, S6 and needs the maintainer at the first flash.

### Q10. Gap limit for `measurement_invalid` (D-15)
Concrete rule, implemented as a pure function over the parsed recording (`measure.CheckGaps(rec, limits)`), limits as flags with these defaults, to be re-tuned from spike S2 and the first recordings:
1. **Total:** missing samples (`Recording.Gaps`) / expected samples (`(last sample t - first cmd t) / period`) **> 2 %** is invalid.
2. **Single hole:** any hole longer than **1 s** (`(Seq difference) * period > 1 s`) is invalid.
3. **Transient:** any hole that overlaps `[cmd.T - period, cmd.T + 2 s]` of a segment whose plan duty differs from the previous segment's by **>= 0.05** is invalid (2 s = `estimate.Settle` 1 s + the 1 s rms window; 1 % ramp stairs are exempt because their transients are negligible). `[VERIFIED: estimate.Settle = time.Second, compare windowLen = time.Second, windowStride = 500 ms]`.
4. **Other ports:** a count increase on a port other than the chosen one during the run is invalid (wrong port / crosstalk).
5. **Reset:** device time or `n` going backwards (reboot) is invalid, and the reader already refuses it.
6. **Stale stream:** no frame for the stream timeout (suggest 5 s, injected clock) aborts the run as `board_unreachable`.

Failing runs write the recording to `<out>.invalid` (never `<out>`) and print `measurement_invalid` with the offending holes and totals in the JSON error. Cumulative counts make the mean over an in-steady-state gap correct, which is why only totals, long holes and transients are fatal.

## Recommended Wave Outline (planner decides)

Bench-first per the ROADMAP ordering rule. Everything marked (no board) can start immediately.

1. **Wave 1 (no board):** register `board_unreachable` / `measurement_invalid`; D-05 text amendments; G-WR-03 fix (`Span.Duty` = plan duty, regression test); `apiclient` split into transport/messages/conn with golden bytes and a long-lived client against a fake Noise server; `analyze/firmware` skeleton, `build.sh`, `make analyze-firmware`, `secrets.example.yaml`, cold-cache build and offline-rebuild proof (S3); `meter_core.h` with C++ tests and the line vectors; YAML config lint, pin golden and drift test (via `git show`).
2. **Wave 2 (board + maintainer):** first flash of the thin firmware (human checkpoint), then S0, S1, S2, S5, S6 and S4 run by the agent with human checkpoints for unplug/power-cycle/link-cut; write `07-SPIKES.md`; adjust period/batch/grammar from S2.
3. **Wave 3 (board):** fused `Board.Segment` seam + FakeBoard port + `NativeBoard` + bare `sil fan-analyze run` (no preflight/abort); first session with the `default` then `holdout` plan unchanged; `fit`, `verify`, `report`; `07-FINDINGS.md`; commit scrubbed recordings under `testdata/real/`; decide any `rec_schema`/plan changes; revisit G-WR-01/02 and G-IN-01 with the first real stop duty.
4. **Wave 4 (hardening):** device-owned lookahead sequencer finished, fail-safe verification on hardware, preflight, abort/defer cleanup, gap rule, key/redaction handling, G-IN-02..04.
5. **Wave 5 (no board needed for most):** `sim_bus` `mode: count` + `meter-host.yaml`; contract test (MEAS-05) and host-leg recovery test (ANLZ-07); README; all gates.

Waves 4 and 5 may run in parallel after Wave 3. Nothing synthetic gates Wave 3.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| PCNT overflow extension | Watch-point ISR with a software accumulator | `accum_count = true` + watch points on the limits | Driver handles the race between overflow and read (`pcnt_unit_get_count` compensation) |
| Periodic sampling | A loop-driven `millis()` tick | `esp_timer` periodic, `ESP_TIMER_TASK` | Drift-free, independent of Wi-Fi/main loop |
| Noise handshake / ciphers | Own crypto | `flynn/noise` (already used) | Never hand-roll crypto |
| Rate from counts | A second estimator for real data | `internal/analyze/estimate.Rate` | One estimator for measured and replayed counts |
| Atomic output files, located TOML errors, clock | New helpers | `writeFileAtomic`, `fanlib.LocateTOMLError`, `clock.Clock` | Existing, wall-clock lint enforced |
| JSON on the device | ArduinoJson / `json:` component | CSV text lines + golden vectors shared by Go and C++ | `json` needs the registry (non-hermetic), and the line is tiny |
| Fan speed entities | `fan:` platform | `output` + own number/text entities | `fan:` saves preferences and quantises to 1 % |
| Duty quantisation | Own rounding rules | Read the same `roundf(state*max_duty)` that ledc applies and verify against `ledc_get_duty` | The hardware defines "applied" |

**Key insight:** the risky parts (counting, timing, crypto, build) are all things ESP-IDF or ESPHome already do correctly; the work is wiring them without letting a default (batch delay, power save, restore modes, unit allocation) quietly change what is measured.

## Common Pitfalls

### Pitfall 1: Pin table taken from the wrong hardware file
**What goes wrong:** the firmware drives and counts the wrong GPIOs; the first fan reads 0 on its port and some other port counts. **Why:** D-06 names `hardware-rev-4.0-base.yaml` (C-sample: ledc GPIO0/6/14/19 inverted, tach GPIO1/7/18/20); the B-sample imports `hardware-rev-4.0a.yaml`. **Evidence:**
```
# hardware-rev-4.0a.yaml:105-122, 168-218 (git show claude/feature-rev-4-0-network-modes:...)
output: ledc pin: GPIO01 id: pwm_fan1 / GPIO00 pwm_fan2 / GPIO07 pwm_fan3 / GPIO06 pwm_fan4, frequency: "25000 Hz" (no inverted)
sensor: pulse_counter pin number: GPIO18 (fan1_speed) / GPIO14 (fan2_speed) / GPIO20 (fan3_speed) / GPIO19 (fan4_speed), mode: INPUT_PULLUP, filters: - multiply: 0.5, update_interval: 1s
# hardware-rev-4.0a.yaml header: "The C-sample has its own pinout in hardware-rev-4.0-base.yaml."
# fancontroller-rev4.0b-esp32c6.yaml: "It imports hardware-rev-4.0a.yaml." and hardware: github://zeroflow/wifi-fancontroller/hardware-rev-4.0a.yaml@dev
```
`[VERIFIED: files read via git show; same pins on branch dev]`. **Avoid:** use the 4.0a table, make S0 prove it on the real board, and put the extract in `pins-rev4.0b.golden`. **Warning sign:** counts on a port other than the one wired.

### Pitfall 2: The pin-drift test silently never runs
The sibling checkout `../wifi-fancontroller` is on `claude/feature-docs-rework` and has no `hardware-rev-4*` file (`ls` found none). "Run when the file is present" therefore skips. **Avoid:** read the file with `git -C ../wifi-fancontroller show <ref>:hardware-rev-4.0a.yaml` for refs `dev` then `claude/feature-rev-4-0-network-modes`, skip only when git, the repo or both refs are missing, and compare against the committed golden extract (which also pins the source ref and sha256).

### Pitfall 3: Fifth PCNT unit
Config validation passes; at runtime the stock sensor `mark_failed()`s and the cross-check silently never reports. **Avoid:** stock cross-check uses `use_pcnt: false`; log the allocated unit count in the info text; S1 asserts all four custom counts and all four stock readings are alive.

### Pitfall 4: ESPHome API defaults change what is measured
`batch_delay: 100ms` coalesces text states, `wifi.power_save_mode: light` adds latency jitter, `reboot_timeout: 15min` reboots an idle board. **Avoid:** `batch_delay: 0ms`, `power_save_mode: none`, `api.reboot_timeout: 0s` in `meter-common.yaml`, asserted by the YAML lint test.

### Pitfall 5: Disconnect trigger fires on strays, and does not fire while another subscriber remains
**Avoid:** condition `not: api.connected: {state_subscription_only: true}` (Q6); document "no other state subscriber on the board"; S4 includes an unauthenticated stray connection that must not change duty.

### Pitfall 6: PWM crosstalk and phantom counts
25 kHz PWM edges share the cable with the tach; the 13 us filter passes anything wider. At 0 % and 100 % ledc is stopped and has no edges, so preflight (at 100 %) cannot see crosstalk. **Avoid:** S1(c) measures it; do not add software debounce to the measurement path (it would change what the product sees); the "other ports stay 0" rule (Q10.4) catches it during a run.

### Pitfall 7: Seam overshoot (Q8)
Keeping `SetDuty` + `Hold` and buffering in `NativeBoard` produces either dropped samples counted as gaps or lines out of time order (the reader refuses them). **Avoid:** fused `Segment` with device-owned dwell from the first real recording.

### Pitfall 8: Quantised cmd duty breaks verify silently (G-WR-03)
A rest cmd of 0.004 drops `start_latency` (35 metrics instead of 36) with exit 0; a 10-bit duty gives names like `steady_up_0.34995112414467255`. **Avoid:** the `Span.Duty` fix and the regression test in Q8; run it before the first real recording is verified.

### Pitfall 9: Error codes missing from the registry
`board_unreachable` and `measurement_invalid` are named in CONTEXT but absent from `Registry` (read in full); `TestRegistryMatchesCallSites` fails on an unregistered code and on a registered one with no call site. **Avoid:** register them in the same commit as their first call site: `board_unreachable` ExitInfra, `measurement_invalid` ExitFailed. If an incompatible-firmware code is wanted (entity names missing, `proto` mismatch), register it the same way.

### Pitfall 10: Key and address leakage
A key in argv shows in `ps`; error strings from `net` carry the address; the ESPHome device name can carry a MAC suffix; build logs can echo the Wi-Fi settings. **Avoid:** key from env `SIL_BENCH_KEY` or `--key-file` (support `--key` per D-02 but print a warning and never echo it), redact in every error (the `fwbuild.cleanOutput` pattern), scrub recordings and spike logs before committing, header `board` is a fixed id.

### Pitfall 11: C++ details on riscv32
`uint32_t` is `unsigned long`: `std::min(13000u, max_ns)` does not compile; use `std::min<uint32_t>`. Use `PRId64`/casts for `int64_t` in `ESP_LOG*`. Compile the portable core on host g++ with `-Wall -Wextra -Werror` (the Makefile flags).

### Pitfall 12: Wall-clock lint
`internal/lint/wallclock_test.go` bans `time.Now/Sleep/After/NewTimer`, `context.WithTimeout`, `net.Dialer.Timeout` and similar outside `internal/clock`. `NativeBoard`, the reader goroutine and `run` take a `clock.Clock` (`clock.WithTimeout`, `clk.Deadline`, as `probe.go` does); device time comes from the device only.

### Pitfall 13: Real fan specifics
Arctic P12 PWM PST: the fan file says "0 rpm below 5 % PWM" (assumed provenance for most values); the first real recording is expected to disagree with several assumed values (D-10, D-34). Do not treat fit misses as tool bugs before reading `07-FINDINGS.md`.

## Code Examples

### ESPHome measuring firmware skeleton (compiled offline in the prototype)
```yaml
# Source: this research (probe2.yaml, built with esphome compile --network none, pinned image)
esp32:
  board: esp32-c6-devkitm-1      # as the B-sample product YAML
  flash_size: 4MB
  framework: {type: esp-idf}
api:
  batch_delay: 0ms
  reboot_timeout: 0s
  encryption: {key: !secret api_key}
  on_client_disconnected:
    - if:
        condition:
          not:
            api.connected: {state_subscription_only: true}
        then:
          - lambda: 'id(meter).failsafe();'        # prototype used output.set_level 100%
wifi: {ssid: !secret wifi_ssid, password: !secret wifi_password, power_save_mode: none}
output:
  - {platform: ledc, pin: GPIO01, id: pwm_fan1, channel: 0, frequency: "25000 Hz"}   # pins of hardware-rev-4.0a.yaml
sensor:
  - platform: pulse_counter
    use_pcnt: false                                  # ISR cross-check, no PCNT unit
    pin: {number: GPIO18, mode: INPUT_PULLUP, allow_other_uses: true}  # shared with fan_meter's PCNT channel
    name: Stock Fan 1 Speed
    update_interval: 1s
    filters: [{multiply: 0.5}]
```

### Go: first golden test of the hand-rolled messages
```go
// Source: bytes generated by aioesphomeapi's protobuf code inside ghcr.io/esphome/esphome:2026.10.1
func TestNumberCommandGolden(t *testing.T) {
	got := encodeNumberCommand(0x12345678, 0.5)
	if hex.EncodeToString(got) != "0d78563412150000003f" { t.Fatalf("got %x", got) }
}
```

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|--------------|--------|
| PlatformIO `espressif32` for ESP32 builds | Native ESP-IDF toolchain (default), PlatformIO deprecated, removal 2027.2.0 | ESPHome 2026.x | Cache is `/cache/idf` (3 GB), not `/cache/platformio`; ARCHITECTURE Anti-Pattern 5 text needs this correction |
| `esphome: platformio_options: build_flags:` | `esphome: build_flags:` | 2026.10.1 (already in STACK) | n/a for C6 build |
| Rev 3.3 / ESP32-S2 bench | Rev 4.0 B-sample / ESP32-C6 (D-05) | 2026-11-14 | 4 PCNT units on C6 (`SOC_PCNT_UNITS_PER_GROUP 4`), 11-bit ledc at 25 kHz |

**Deprecated/outdated:** the ARCHITECTURE §8 "dumb sampler, host sequences everything" (superseded by D-13); the S2 GPIO12-15/16/17/18/21 pin lines; PITFALLS Pitfall 20's no-command watchdog (rejected by D-18).

## Runtime State Inventory

Not a rename/refactor/migration phase. The D-05 amendment is a text edit; the places to edit, found by grep:

| Category | Items Found | Action Required |
|----------|-------------|------------------|
| Stored data | None — verified: no runtime datastore carries "Rev 3.3 board" for the analysis chain | none |
| Live service config | None — no external service | none |
| OS-registered state | None | none |
| Secrets/env vars | New: `SIL_BENCH_DEVICE`, `SIL_BENCH_KEY` (names recommended); `analyze/firmware/secrets.yaml` (already covered by the existing `secrets.yaml` rule in `.gitignore`) | document in `analyze/README.md` |
| Build artifacts | `analyze/firmware/build/` (covered by `build/` in `.gitignore`) and the 3 GB toolchain cache under `$XDG_CACHE_HOME/sil/analyze-firmware` | document; nothing to commit |

Text amendments (D-05): ROADMAP.md lines 24, 37, 50, 183, 187, 189, 191, 210 ("Rev 3.3", "ESP32-S2") and REQUIREMENTS.md MEAS-01 (line 44) and MEAS-02 (line 45) are the only requirement lines that name the board (MEAS-03/04 carry no board wording, so D-05's "MEAS-01..04" reduces to those two plus a traceability note); line 73 (`Rev 3.3 has no current or airflow sensing`) is out of scope. ROADMAP.md line 140 is Phase 6 history and is left alone. ROADMAP line 189 also carries the "ESP32-S2 PCNT unit count" research question, answered here (4 units on the C6).

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | Arctic P12 tach is 2 pulses per revolution (page silent, Intel spec) | Q9 S0 | rpm 2x/0.5x off; S0 checks against the 1800 rpm reference |
| A2 | The IoT subnet is reachable from this host (host sits on a different LAN subnet behind the router; not probed, no device address known) | Environment | spikes cannot run; routed path may also block mDNS (irrelevant, IP is used) |
| A3 | A 4-wire fan with a floating PWM line runs at full speed before firmware setup | Q6 | brief low-speed window at boot; S4 observes |
| A4 | IDF may write PHY calibration data to NVS on a first boot | Q6 | "no flash writes" test must use second and later boots |
| A5 | LEDC AUTO clock selects the 80 MHz PLL divider for 25 kHz x 2048 | Q2 | bit depth could differ from 11; S5 reads it back |
| A6 | A template `number` does not round commanded values to `step` | Q2 | applied duty differs from the formula; S5 checks |
| A7 | Wi-Fi loss and latency numbers on the bench network | Q3, Q9 | gap-rule defaults need re-tuning; S2 measures |
| A8 | ISR cross-check and PCNT can share a pad at runtime | Q1 | cross-check unusable; fall back to cross-checking against nominal rpm, S1 decides |
| A9 | Existing Phase 6 recovery bands hold for the host leg | Q7 | ANLZ-07 needs its own calibration |

## Open Questions (RESOLVED)

Annotated at plan revision (2026-11-14): every question carries its disposition, **RESOLVED** (decided, with the owning plan) or **GATED** (decided at the named blocking checkpoint, and not before).

1. **Which hardware package is the bench board?**
   - Known: B-sample YAML -> `hardware-rev-4.0a.yaml` (verified); CONTEXT cites the C-sample base file.
   - Unclear: whether the desk board matches (reworked boards exist: the C-sample 4 MB variant is a separate file).
   - Recommendation: ask the maintainer to confirm the silkscreen revision before S0; S0 is the proof either way.
   - **GATED:** decided by the maintainer at the 07-04 Task 1 `checkpoint:decision` (option group `pins:`) before any pin is written; proven by spike S0 at 07-06 Task 2, whose failure takes route R-S0-PINS (07-06); the choice is pinned by the golden and TestPinDrift of 07-13.
2. **Immediate fail-safe on Wi-Fi loss (`wifi: on_disconnect`)?** Beyond MEAS-02 and D-18's "no extra machinery" but only one trigger; recommend adding it and noting it in the README, maintainer decides.
   - **RESOLVED:** not adopted, because locked decision D-18 rules out safety machinery beyond MEAS-02 (07-04, assumption OQ2-WIFI). Spike S4(d) at 07-07 measures the silent-link latency through the API keepalive, and 07-SPIKES.md records it for the maintainer (route R-S4-SILENT); a Wi-Fi-loss trigger is added only with the maintainer's agreement there.
3. **Overlapped last-record publishing as loss insurance** if S2 shows coalescing loss: contradicts the spirit of D-15 (a one-record ring); only adopt with the maintainer's agreement.
   - **RESOLVED:** not adopted, per D-15 (gaps recorded, no resend); 07-07 Task 3 states it in the 07-SPIKES.md Decisions section. If S2 shows coalescing loss, route R-S2-RATE (07-06) takes it to the maintainer, who alone can adopt it.
4. **Where invalid recordings go** (`<out>.invalid` recommended) and whether the gap defaults need flags beyond the three numbers.
   - **RESOLVED:** `<out>.invalid` (atomic write, named in the error detail); the gap defaults are the three numbers of Q10 plus the other-port and reset rules, all flags, with defaults from 07-SPIKES.md S2 and 07-FINDINGS.md (07-09, assumption OQ4-INVALID).
5. **ANLZ-07 run length and bands:** the full `default` plan is ~21 min real time. Opt-in long target vs a trimmed plan with relaxed bands is a planner/maintainer call.
   - **RESOLVED:** the full `default` plan once, in the opt-in long target `make e2e-meter-recovery` (not in `make check` or `make e2e`), judged with the unchanged Phase 6 bands; a band miss goes to the maintainer and is never widened by the executor (07-12, assumption OQ5-LENGTH).
6. **`rec_schema` additions** (header fields for ledc bits, firmware id, per-sample segment index) are decided in `07-FINDINGS.md`; the segment index in sample records is firmware-side only until then.
   - **GATED:** decided in 07-FINDINGS.md at the 07-08 Task 3 `checkpoint:decision` (assumption OQ6-REC-SCHEMA), after the first real recording; until then the segment index and the applied duty k travel only in the device's sample records (07-01 grammar), and a bump keeps the rec_schema 1 reader for the committed fixtures (D-11).

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| docker | firmware build, e2e | yes | 29.9.3 | — |
| pinned ESPHome image | build, e2e | yes (digest matches) | 2026.10.1 | — (never pulled by sil) |
| Go | all Go work | yes | 1.27.3 | — |
| g++ | `make test-cpp` | yes | 12.2.0 | `make test-cpp-image` (image gcc) |
| uv / python3 | contract tests (`make test-contract`) | yes | uv present, Python 3.11.2 | — |
| jq | log inspection | yes | — | — |
| socat | bus inspection | no | — | not required |
| Network for the one-time toolchain fetch | MEAS-04 | yes (fetch succeeded this session) | ~3 GB, ~6 min | — |
| Free disk | toolchain cache | yes | 74 GB free on `/` | — |
| The Rev 4.0 B-sample board, fan, Wi-Fi | all bench work | not probed (no hardware access in research) | — | none; phase is hardware + human gated |
| Sibling repo `../wifi-fancontroller` | pin-drift test | yes, but working tree has no Rev 4.0 file | refs `dev` and `claude/feature-rev-4-0-network-modes` hold it | skip only if git/refs missing |

**Missing dependencies with no fallback:** the physical board and the maintainer for flashing and physical steps.
**Missing dependencies with fallback:** none.

## Validation Architecture

(`workflow.nyquist_validation` is `false` in `.planning/config.json`; this section is included because the research request asks for it.)

### Test Framework
| Property | Value |
|----------|-------|
| Framework | Go stdlib `testing` (go 1.27, `-race`), host g++ tests under `tests/cpp`, pytest via `uv` for contract, Go e2e under tag `sil_e2e` |
| Config file | `Makefile` (targets `check`, `test`, `test-pkg`, `vet`, `fmt-check`, `test-cpp`, `test-cpp-image`, `e2e`, `test-contract`) |
| Quick run command | `make test-pkg PKG=./internal/analyze/measure RUN=TestName` (also `./internal/apiclient`, `./internal/cli`, `./internal/analyze/recording`) |
| Full suite command | `make check` (= `fmt-check vet test test-cpp`); then `make test-cpp-image` and `make e2e E2E_RUN=...` |

### Phase Requirements -> Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|--------------|
| MEAS-01 | Spike results recorded, scrubbed, acted on | manual + doc check | bench procedure S0..S6; `test -f .planning/phases/07-*/07-SPIKES.md` | no, Wave 0 doc |
| MEAS-01 (S3) | Cold build + offline rebuild | opt-in integration (docker) | `make analyze-firmware` then `make analyze-firmware-offline-check` | no, Wave 0 |
| MEAS-02 | Fail-safe logic: boot, disconnect trigger, abort, queue-clear | C++ unit (always-run) + YAML lint (Go, always-run) | `make test-cpp`; `make test-pkg PKG=./internal/analyze/firmwarecfg RUN=TestFirmwareConfig` | no, Wave 0 |
| MEAS-02 | Real board: boot/kill/cut, no flash writes | bench-gated | `SIL_BENCH_DEVICE=... SIL_BENCH_KEY=... make test-pkg PKG=./internal/analyze/measure RUN=TestBenchFailsafe` (skips when unset) | no, Wave 0 |
| MEAS-03 | Sequencer timing, batcher, line grammar both sides | C++ unit + Go vectors (always-run) | `make test-cpp`; `make test-pkg PKG=./internal/analyze/measure RUN=TestLines` | no, Wave 0 |
| MEAS-03 | NativeBoard against a Go fake device equals FakeBoard output | Go (always-run) | `make test-pkg PKG=./internal/analyze/measure RUN=TestNativeBoardEquivalence` | no, Wave 0 |
| MEAS-04 | Build script chooses `none` when cache present; target exists | Go/shell lint (always-run); build is opt-in | `make test-pkg PKG=./internal/analyze/firmwarecfg RUN=TestBuildScript` | no, Wave 0 |
| MEAS-05 | Messages golden bytes, ping answered, disconnect handled, plaintext refused | Go unit with fake Noise server (always-run) | `make test-pkg PKG=./internal/apiclient` | extend `probe_test.go` |
| MEAS-05 | Contract against the host firmware: entities by name, >65 s idle survives keepalive | e2e (docker) | `make e2e E2E_RUN=TestMeterContract` | no, Wave 0 |
| MEAS-06 | Preflight bands, other-port refusal, abort sends 100 % last, JSON/exit codes, gap rule | Go (always-run) | `make test-pkg PKG=./internal/cli RUN=TestRun` ; `PKG=./internal/analyze/measure RUN=TestCheckGaps` | no, Wave 0 |
| MEAS-06 | Real board run end to end | bench-gated | `SIL_BENCH_DEVICE=... make test-pkg PKG=./internal/cli RUN=TestBenchRun` | no, Wave 0 |
| ANLZ-07 | Fit recovers known params via host firmware over the native API | e2e long (docker, ~25 min) | `make e2e E2E_RUN=TestMeterRecovery` (opt-in env) | no, Wave 0 |
| D-12 | Quantised cmd duty gives identical verdict names and 36 metrics | Go (always-run) | `make test-pkg PKG=./internal/analyze/compare RUN=TestQuantisedCmdDuty` | no, Wave 0 |
| D-11 | Committed real recordings still fit/verify/report | Go (always-run) | `make test-pkg PKG=./internal/cli RUN=TestRealRecordings` | after first recording |
| Registry | New codes registered and used | Go (always-run) | `make test-pkg PKG=./internal/apperr RUN=TestRegistryMatchesCallSites` | exists |
| Pins | Firmware pins equal the B-sample table | Go (always-run, skips if git/refs absent) | `make test-pkg PKG=./internal/analyze/firmwarecfg RUN=TestPinDrift` | no, Wave 0 |

### Sampling Rate
- **Per task commit:** `make test-pkg PKG=<touched package> RUN=<new test>` plus `make fmt-check vet`
- **Per wave merge:** `make check` (includes `test-cpp`); add `make test-cpp-image` for the C++ core
- **Phase gate:** `make check`, `make test-cpp-image`, `make e2e` for the new contract/host-leg tests, bench-gated tests run once with the board attached, then `/gsd-verify-work`

### Wave 0 Gaps
- [ ] `internal/analyze/firmwarecfg/` (Go tests only: YAML config lint, pin drift, build-script check; reads `analyze/firmware/**`)
- [ ] `internal/analyze/measure/{native,lines,gaps,preflight}.go` + tests, and a Go fake device (in-process Noise server on virtual time backed by `model.Plant`) shared by the tests
- [ ] `internal/apiclient/{transport,messages,conn}.go` + golden vectors
- [ ] `analyze/firmware/**` (YAMLs, component, `meter_core.h`, `vectors/meter_lines.tsv`, `build.sh`, `pins-rev4.0b.golden`), `tests/cpp/test_meter_core.cpp` wired into `test-cpp` and `test-cpp-image`
- [ ] `components/sim_bus` `mode: count` (+ C++ unit test) for the host leg
- [ ] Makefile: `analyze-firmware`, `analyze-firmware-offline-check`; no new build tags (so `make vet` needs no change)
- [ ] `internal/apperr/codes.go`: `board_unreachable`, `measurement_invalid`
- [ ] `07-SPIKES.md`, `07-FINDINGS.md`, `testdata/real/` (after the first session)

## Security Domain

`security_enforcement` is on (ASVS level 1, block on high).

### Applicable ASVS Categories
| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | yes (device auth) | Noise_NNpsk0 pre-shared key per board; refuse plaintext (`plaintext_api`), refuse a rejected handshake; never log the key |
| V3 Session Management | no | single long-lived connection, no sessions |
| V4 Access Control | limited | device accepts any holder of the PSK; keep other state subscribers off the board (fail-safe depends on it) |
| V5 Input Validation | yes | strict, capped parsing of every device-supplied byte: frame size <= 65535 by protocol, line length cap, record count and value ranges, entity names, `proto` version; refuse not skip; reuse the recording reader's caps (800,000 samples) |
| V6 Cryptography | yes | `flynn/noise` only; no hand-rolled crypto |
| V7 Error handling and logging | yes | redact key, address, SSID in errors and logs; slog on stderr, JSON on stdout |
| V9 Communications | yes | encrypted API only; Wi-Fi on the maintainer's IoT network; no plaintext fallback |
| V14 Configuration | yes | `secrets.yaml` gitignored, `secrets.example.yaml` documents keys, no real IP/SSID/key/MAC in the repo, fixtures scrubbed |

### Known Threat Patterns for this stack
| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Hostile or faulty device floods or garbles frames | DoS / Tampering | frame, line, record and sample caps; tolerate nothing malformed; abort with `board_unreachable`/`measurement_invalid`, send 100 % |
| Key disclosure through argv, env dump, logs, recordings, fixtures | Information disclosure | env/key-file input, redaction helper, header carries only a fixed board id, fixture scrub check in a test |
| Overwriting an input with `--out` | Tampering | existing `checkOutNotInput` guard extended to `run` (plan file, base fan) |
| Wrong/forged firmware (entity names missing, other `proto`) | Spoofing | fail closed on `proto` and missing entities; compare `esphome_version` to the pin and require an explicit flag to continue |
| Stray LAN client keeps the board "connected" | Elevation / availability | disconnect trigger uses `state_subscription_only`; documented bench rule |
| Unattended fan left at a test duty | Safety | boot and disconnect fail-safe, abort path sends 100 % (D-18) |

## Sources

### Primary (HIGH confidence)
- Pinned image `ghcr.io/esphome/esphome:2026.10.1`: `components/pulse_counter/{pulse_counter_sensor.cpp,.h,sensor.py}`, `components/ledc/{ledc_output.cpp,.h,output.py}`, `components/api/{api.proto,api_connection.{h,cpp},api_connection_buffer.h,api_server.{h,cpp},api_overflow_buffer.h,__init__.py}`, `components/text_sensor/text_sensor.cpp`, `components/esp32/{__init__.py,preferences.cpp}`, `components/wifi/{__init__.py,wifi_component.cpp}`, `components/preferences/__init__.py`, `components/template/text/__init__.py`, `core/__init__.py`, `core/config.py`, `const.py`, `pins.py`, `build_helpers/tools_cache.py`, `/entrypoint.sh`, `aioesphomeapi` generated protobuf (read and executed in the image)
- ESP-IDF 5.5.6 as downloaded by the pinned image: `components/soc/esp32c6/include/soc/soc_caps.h`, `components/esp_driver_pcnt/src/pulse_cnt.c`, `components/esp_driver_ledc/src/ledc.c`, `components/esp_timer/src/esp_timer.c`
- Product hardware packages: `git -C ../wifi-fancontroller show claude/feature-rev-4-0-network-modes:{hardware-rev-4.0a.yaml,hardware-rev-4.0-base.yaml,hardware-rev-4.0.yaml,fancontroller-rev4.0b-esp32c6.yaml}`; same pins on ref `dev`
- This repo: `internal/analyze/{measure,recording,estimate,compare}`, `internal/apiclient/probe.go`, `internal/apperr/codes.go`, `internal/fwbuild/{fwbuild.go,lint.go}`, `internal/lint/wallclock_test.go`, `components/sim_bus/*`, `protocol/PROTOCOL.md`, `examples/rev33.yaml`, `e2e/*`, `tests/*`, `Makefile`, `.gitignore`, `.planning/**` (CONTEXT, ROADMAP, REQUIREMENTS, STATE, Phase 6 REVIEW-GAPS and deferred items, research ARCHITECTURE/FEATURES/PITFALLS)
- Executed in this session: cold C6 build (372 s), offline rebuild (11 s), offline build of the PCNT/ledc/API prototype, config rejection of misplaced `allow_other_uses`, ledc bit-depth loop

### Secondary (MEDIUM confidence)
- Context7 `/websites/espressif_projects_esp-idf_en_v5_4_3_esp32c6` and docs.espressif.com PCNT page: `accum_count` and watch-point compensation, glitch filter on APB clock, ISR-context allowed functions, `pcnt_new_unit` error codes

### Tertiary (LOW confidence)
- None used for claims; unverified items are in the Assumptions Log.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH, no new packages, versions read from the image and go.mod
- Architecture: HIGH for firmware/API mechanics (source read, compiled), MEDIUM for the seam and host-leg designs (reasoned from the code, not implemented)
- Pitfalls: HIGH for those observed or read in source; MEDIUM for crosstalk and Wi-Fi behaviour (need S1/S2)

**Research date:** 2026-11-14
**Valid until:** 2026-12-14 (pinned image and IDF are fixed; the bench findings S0..S6 may reopen the instrument design)
