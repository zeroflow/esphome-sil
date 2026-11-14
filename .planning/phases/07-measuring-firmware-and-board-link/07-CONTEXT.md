# Phase 7: Measuring Firmware and Board Link - Context

**Gathered:** 2026-11-14
**Status:** Ready for planning

<domain>
## Phase Boundary

A real fan on a real board is recorded as early as possible, and what the recording shows shapes the rest. Hardware spikes settle the instrument design. One real Arctic P12 recording goes through the Phase 6 chain (`fit`, `verify`, `report`). Then the measuring firmware (fail-safe at 100 %), the Go native API client and `sil fan-analyze run` are hardened so a board can be measured safely and repeatably. Synthetic-fan recovery through the host firmware (ANLZ-07) runs as a regression test and never gates real data. Requirements: MEAS-01..06, ANLZ-07.

**Board change (this discussion):** the bench board is a **Rev 4.0 B-Sample (ESP32-C6-MINI-1-N4, 4 MB flash, esp-idf)**, not a Rev 3.3 (ESP32-S2). Phase 7 targets Rev 4.0 only (D-05).

Ordering rule (ROADMAP, 2026-11-13): bench-first. The waves are spikes, then the thinnest path to a real recording (SC2), then hardening (SC3..SC5). Nothing synthetic gates real data. Any tolerance, band, plan or format choice Phase 6 made on synthetic fans is open to change once the first real recording exists (Phase 6 D-33, D-34).

Not in this phase: the calibration campaign, the pre-registered tolerance and promotion into the library (Phase 8); ISR edge timestamps (MEAS-07, only if spike S1 demands them); parallel multi-port measurement.

</domain>

<decisions>
## Implementation Decisions

### Bench setup and target board
- **D-01:** The bench is one Rev 4.0 B-Sample board on USB at the maintainer's desk, joined to the maintainer's IoT Wi-Fi network (a separate IoT subnet), which this dev host can reach. hil-rig is not used in this phase.
- **D-02:** Secrets: `analyze/firmware/secrets.yaml` is gitignored, and a committed `secrets.example.yaml` documents the keys (Wi-Fi SSID/PSK, API Noise key). Each board gets its own Noise key, passed to `sil fan-analyze` through `--key` or an env var. No real IP, SSID or key is committed.
- **D-03:** Flashing is manual. `make analyze-firmware` only builds, through the pinned ESPHome image. `analyze/README.md` documents the flash commands (first flash over USB, OTA afterwards). Flashing is not wrapped in a make target and is not part of `make check`.
- **D-04:** The board is addressed by `--device HOST:PORT` (and an env var, e.g. `SIL_BENCH_DEVICE`, for bench-gated tests). Bench-gated tests skip cleanly when it is unset.
- **D-05:** The measuring firmware targets **Rev 4.0 (ESP32-C6) only**. The planner amends MEAS-01..04 in REQUIREMENTS.md and the ROADMAP Phase 7/8 text from "Rev 3.3 / ESP32-S2" to "Rev 4.0 / ESP32-C6". The spike list changes the same way: "cold-cache ESP32-S2 build" becomes a cold-cache ESP32-C6 (esp-idf) build. A fan fit describes the fan, so Phase 8 calibration on Rev 4.0 stays valid; the recording header carries the board id and revision. — **Reversibility:** costly — firmware pin table, PCNT/ledc details and the requirements text are C6-specific; adding Rev 3.3 later means a second pin package and an S2 build check.
- **D-06:** The pin table comes from the Rev 4.0 hardware package (`../wifi-fancontroller`, branch `claude/feature-rev-4-0-network-modes`, `hardware-rev-4.0-base.yaml`): `ledc` at 25 kHz on GPIO0/6/14/19, tach `pulse_counter` on GPIO1/7/18/(4th per file) with `INPUT_PULLUP`-style config, `multiply: 0.5`, `update_interval: 1s`. The measuring firmware re-declares its own minimal pin table (ARCHITECTURE §8 pattern) and does not include the product package. A pin-drift test against that file runs when the file is present and is skipped otherwise. The B-sample product YAML (`fancontroller-rev4.0b-esp32c6.yaml`) is the reference for board/flash settings (4 MB, N4 module).
  - **D-06 amendment (2026-11-14, maintainer, 07-04 Task 1, choice `pins:rev40a-b-sample`):** the measuring firmware uses `hardware-rev-4.0a.yaml` (B-sample): `ledc` at 25 kHz on GPIO1/0/7/6 (fan 1..4, not inverted), tach `pulse_counter` on GPIO18/14/20/19 (fan 1..4). No silkscreen revision was given. Spike S0 (07-06) proves the table on the real board.
- **D-07:** Assumption A11 (30 rpm per pulse at ppr 2, 1 s window) is carried over. Rev 3.3 includes Rev 3.1's `pulse_counter` (`multiply: 0.5`, 1 s), and Rev 4.0 uses the same convention. Spike S1 confirms the real edge count per revolution on the C6 board.

### Bench operation
- **D-08:** The agent runs spikes and recordings over the network from this host. The maintainer flashes by hand and does the physical steps (plug or unplug the fan, power cycle, watch the fan). Each physical step is a human checkpoint in the plan.

### Thinnest path to the first real recording (SC2)
- **D-09:** The first recording is taken by a **minimal `NativeBoard`** behind the existing `measure.Board` seam (Noise dial, set duty, read device-stamped samples), plus a bare `sil fan-analyze run` with no preflight and no abort handling yet. The recording is real `rec_schema` 1 from day one. Hardening (SC3..SC5) grows this same code path; there is no throwaway capture tool.
- **D-10:** The first session runs the built-in Phase 6 `default` and `holdout` plans **unchanged**. Where they misfit a real fan is itself the SC2 finding. Plan changes come after the recording.
- **D-11:** The first session produces `07-FINDINGS.md`: the sample rate and format the board really delivers, real tach noise, repeatability, and every model or plan misfit, each with a decision (fix now / decimal phase / Phase 8). The raw real recordings are committed under `testdata/real/` as fit/verify/report regression fixtures. They must contain no secrets (device address or key). — **Reversibility:** costly — committed fixtures become test inputs; a later `rec_schema` bump needs a reader for them or a re-recording.
- **D-12:** Phase 6 review finding **G-WR-03** (quantised cmd duty drops `start_latency` and produces float-garbage metric names) is fixed in the thin path, **before** the first real recording is verified: roles and metric names come from the plan segment, not from the cmd duty. G-WR-01/02 and G-IN-01 (stop-duty rule) are revisited after the first real stop duty is fitted. G-IN-02..04 go into the hardening waves.

### Sequencing and sample flow (MEAS-03)
- **D-13:** **Hybrid sequencing.** The host walks the plan. The device executes each timed primitive itself (step to X, ramp at rate R, hold) on device time, so duty edges carry no Wi-Fi jitter, and reports the device time at which each duty change took effect. This satisfies MEAS-03 ("runs step, start and stop sequences itself") without uploading whole plans. The current `Board` seam (`SetDuty` returns device time, `Hold`) may need a ramp primitive and/or a port argument; the planner extends it so `FakeBoard` and `NativeBoard` stay interchangeable (Phase 6 D-01). — **Reversibility:** costly — firmware entity/command surface, NativeBoard, FakeBoard and the runner all depend on the primitive set.
  - **D-13 amendment (2026-11-14, maintainer, plan-check):** for Phase 7 the device primitives are step-to-X and hold; a ramp is walked by the host as 1 % stairs, each stair a device-timed step. No device ramp primitive is built in Phase 7. 07-08 revisits this against the first real recording.
- **D-14:** Samples reach the host as **batched `text_sensor` lines**: each publish carries several records `seq,t_us,count[,applied_duty]` (for example 5 records of 100 ms per 500 ms publish). The batch size and sample period come from spike S2 (achievable rate under Wi-Fi load). The host orders and interprets by device time and seq, never by arrival time.
- **D-15:** **Gaps are recorded, never filled.** A seq hole stays a hole in the recording. Cumulative counts keep the mean over a gap correct. Above a gap limit (e.g. >2 % of samples, or any gap inside a step transient) the run is marked `measurement_invalid`. The exact limit is the planner's/researcher's call. No device ring buffer and no resend.
  - **D-15 clarification (2026-11-14, maintainer, plan-check):** a bounded handoff queue on the device between the sample timer task and the main loop (07-01, 64 records) is allowed. It is not a resend buffer: overflow becomes a seq hole, and nothing is ever resent.
- **D-16:** **Instrument:** a custom component reads the PCNT hardware counter (cumulative, overflow-extended) and stamps it with `esp_timer` at each sample tick. A stock `pulse_counter` 1 s rpm channel stays alongside as the cross-check (MEAS-03). ISR edge timestamps (MEAS-07) are added only if spike S1 shows counts are not enough.
- **D-17:** **Duty resolution:** the host sends a float duty. The firmware applies it through `ledc` at its real bit depth (25 kHz on the C6) and reports the applied, quantised duty in the sample records and the duty-change acknowledgment. This feeds the G-WR-03 fix (D-12).

### Fail-safe, abort and preflight (MEAS-02, MEAS-06)
- **D-18:** The fail-safe is exactly MEAS-02: all fans to 100 % on boot and when the API client disconnects, with no host attached and no flash writes. **No extra heartbeat or lease watchdog.** The maintainer's reasoning: the board is for measurement only and cools nothing, so 100 % is a defined bench state, not thermal protection. Aborting `run` (Ctrl-C, error) commands 100 % on all ports before it disconnects. The disconnect trigger then covers a crashed host.
- **D-19:** **Preflight** (`sil fan-analyze run`): at 100 % the chosen port must read within ±30 % of the base `fan.toml` max rpm (or 300..5000 rpm without `--base`), and every other port must read 0 over a ~3 s window. A failure is refused with `measurement_invalid` and the readings in the JSON error. The thresholds are flags.

### Claude's Discretion
- The spike list and pass criteria for MEAS-01 (S1 count fidelity under Wi-Fi load, S2 achievable sample/publish rate, cold-cache C6 build, fail-safe on boot/disconnect), within D-05/D-07/D-14/D-16.
- Entity names and command surface of the measuring firmware (number/button/text entities for primitives), and the sample-line grammar, within D-13/D-14/D-17.
- The native API client stays **Noise only** (ROADMAP SC5, MEAS-05). It extends `internal/apiclient` with hand-rolled messages whose IDs and fields are read from the pinned 2026.10.1 `api.proto` (ARCHITECTURE §7).
- How the ANLZ-07 host-firmware leg is built: for example a host build exposing the same entity surface with `sim_*` IO against `sil up`. It must exercise the same `NativeBoard` and runner code.
- Whether `rec_schema` 1 needs a bump after the first recording (expected per Phase 6 D-33), and plan timing changes, are decided in `07-FINDINGS.md`.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase scope and requirements
- `.planning/ROADMAP.md` §Phase 7 — goal, gate, ordering rule, research questions, success criteria SC1..SC6 (board wording to be amended per D-05)
- `.planning/REQUIREMENTS.md` — MEAS-01..06, ANLZ-07, MEAS-07 (deferred ISR edges); MEAS-01..04 to be amended to Rev 4.0 / C6
- `.planning/STATE.md` §Blockers/Concerns — Phase 7 items (PCNT/ISR, sample rate, api.proto IDs, Phase 6 review debt)

### Phase 6 carry-over
- `.planning/phases/06-fan-analyze-offline-core/06-CONTEXT.md` — D-01 (Board seam, run reuses runner), D-04/D-33 (count-domain format, provisional rec_schema 1), D-05 (sample period from header), D-34 (synthetic bands are regression only)
- `.planning/phases/06-fan-analyze-offline-core/06-REVIEW-GAPS.md` — G-WR-01..03, G-IN-01..04 and their Phase 7 dispositions
- `.planning/phases/06-fan-analyze-offline-core/deferred-items.md` — G-WR-03 detail (metrics.go:116), stop-duty items, open seed items to revisit on real data

### Design research
- `.planning/research/ARCHITECTURE.md` §7 (fan-analyze verbs, apiclient layout, Board seam), §8 (measuring firmware YAML location, own pin table; its "dumb sampler" is superseded by D-13), Anti-Pattern 5 (non-hermetic esp-idf build), Open Questions (api.proto IDs, 100 ms publish rate)
- `.planning/research/FEATURES.md` — fast tach path, measuring firmware row, repeatability and tolerance rules
- `.planning/research/PITFALLS.md` — count-domain and window-alignment pitfalls
- `.planning/research/STACK.md` / `.claude/CLAUDE.md` — pinned ESPHome 2026.10.1 image and digest

### Hardware (product repo, outside this repo)
- `../wifi-fancontroller` branch `claude/feature-rev-4-0-network-modes`: `hardware-rev-4.0-base.yaml` (C6 pin table, ledc 25 kHz, pulse_counter multiply 0.5 / 1 s), `hardware-rev-4.0.yaml`, `fancontroller-rev4.0b-esp32c6.yaml` (A/B sample, N4 4 MB)
- `../wifi-fancontroller/hardware-rev-3.1.yaml` — origin of the A11 tach convention (Rev 3.3 includes it)

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- `internal/analyze/measure/measure.go`: `Board` interface (`SetDuty(ctx, duty) (deviceTime, error)`, `Hold(ctx, d) ([]recording.Sample, error)`, `Info()`). `NativeBoard` implements it next to `fakeboard.go`.
- `internal/analyze/measure/plan.go`: built-in `default` / `holdout` plans and the strict plan TOML. They are used unchanged for the first recording (D-10).
- `internal/analyze/recording`: rec_schema 1 reader and writer (header, cmd, sample lines, sha256).
- `internal/apiclient/probe.go`: proven Noise_NNpsk0 handshake (`flynn/noise`) and frame exchange. It is split into transport/messages/conn per ARCHITECTURE §7.
- `internal/cli/analyze*.go`: the `fan-analyze` verb group (`simulate`, `fit`, `verify`, `report`). `run` is added here.
- `e2e/api_client.py` and the contract-test harness: patterns for testing against the host firmware `sil up` runs (MEAS-05 contract test, ANLZ-07 host leg).

### Established Patterns
- Wall-clock lint: the runner takes a `clock.Clock`. `NativeBoard` time comes from the device; host time is used only for timeouts through the injected clock.
- apperr codes: `board_unreachable` (infra), `measurement_invalid` / `tolerance_exceeded` (failed). JSON on stdout, slog on stderr.
- Strict TOML with located errors for any new config (plan/tolerance precedent).
- The esp-idf build is non-hermetic (one-time toolchain fetch, the accepted locality exception), then must rebuild offline (MEAS-04, SC3). It stays out of `examples/`, `sil up` and `make check`.

### Integration Points
- `compare/metrics.go:116` (G-WR-03): metric roles and names must come from plan segments (D-12).
- A `Board` seam extension (ramp primitive / port argument, D-13) touches `FakeBoard`, `measure.Run` and its tests.
- New `analyze/firmware/` (C6 YAML + custom PCNT component + README) and `make analyze-firmware`.

</code_context>

<specifics>
## Specific Ideas

- The maintainer's framing of the fail-safe: "it's for measurement only, no cooling". Don't build safety machinery beyond MEAS-02.
- The board sits on the IoT network and is reachable from the dev host, so the agent can drive spikes and recordings itself, with the maintainer on call for the physical steps.
- C6 has 4 PCNT units. Four custom count channels plus a stock `pulse_counter` cross-check would need 5. Research must settle how the cross-check coexists (share a unit, take one port's unit, or software counting on the cross-check pin) before the firmware design is fixed.
- **Bench probe (2026-11-14, before execution):** from this dev host, the desk board is reachable on the IoT network. Native API port 6053 and ESPHome OTA port 3232 are open; port 80 is closed (no web server). The OTA handshake of the firmware currently on the board answers `OTA_RESPONSE_AUTH_OK` (0x41) without any auth challenge, so it accepts OTA **without a password**. The probe stopped after the auth step; nothing was uploaded. The first connect to 3232 failed once, then connected at once (watch for this in bench tests). Consequences:
  - The **first flash** of the measuring firmware can go over OTA from this host (`firmware.ota.bin` via the pinned image) instead of USB. USB stays the fallback, and is the only path if the board ever stops answering. Who runs the flash stays as D-08 says (the maintainer), unless the maintainer hands the OTA step to the agent at the 07-06 Task 1 checkpoint.
  - The measuring firmware itself sets `ota: password: !secret ota_password` (07-04, T-07-10), so OTA without a password ends with the first flash of the measuring firmware.
  - The device address is never committed (D-02). It lives only in `${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env`.

</specifics>

<deferred>
## Deferred Ideas

- Measuring firmware on hil-rig (supervisor serial bridge, isolated HIL network, flasher): possible later for unattended or remote runs.
- A Rev 3.3 (ESP32-S2) pin package for the measuring firmware: only if an S2 board must be measured.
- Host heartbeat/lease watchdog for the fail-safe: rejected for now (D-18). Reconsider only if the measuring firmware ever drives a load that needs cooling.
- Device ring buffer with resend of missing samples: rejected in favour of recording gaps (D-15).
- Parallel multi-port measurement: after single-port repeatability is proven.

</deferred>

---

*Phase: 07-measuring-firmware-and-board-link*
*Context gathered: 2026-11-14*
