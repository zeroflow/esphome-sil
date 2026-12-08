# Roadmap: esphome-sil

## Milestones

- ✅ **v0.1.0 MVP** — Phases 1-3.1 (shipped 2026-11-10) — [archive](milestones/v0.1.0-ROADMAP.md)
- 🚧 **v0.2.0 Real Fans** — Phases 4-8 (in progress)

## Phases

<details>
<summary>✅ v0.1.0 MVP (Phases 1-3.1) — SHIPPED 2026-11-10</summary>

- [x] Phase 1: Closed-Loop Fan Skeleton (13/13 plans) — completed 2026-11-10
- [x] Phase 2: Full Rev 3.3 Bench (8/8 plans) — completed 2026-11-09
- [x] Phase 3: Live Web UI (12/12 plans) — completed 2026-11-10
- [x] Phase 3.1: Address tech debt (INSERTED) (3/3 plans) — completed 2026-11-10

Full phase details: `milestones/v0.1.0-ROADMAP.md`. Requirements: `milestones/v0.1.0-REQUIREMENTS.md`. Phase directories: `milestones/v0.1.0-phases/`.

</details>

## 🚧 v0.2.0 Real Fans

**Milestone Goal:** The simulated fan behaves like a real, measured fan, including when it breaks, and its parameters come from measuring real fans on a Rev 4.0 (ESP32-C6) board instead of assumptions.

**Overview:** v0.2.0 moves from an assumed fan to a measured one in five vertical slices. Phase 4 replaces the linear model with fan model v2 behind one `model.Plant` and an explicit `fan.toml` schema 2, so every later phase builds on the same deterministic code path while schema 1 files keep behaving as in v0.1.0. Phase 5 puts runtime fault injection on top of that model, end to end from CLI/JSON to the web page. Phase 6 builds the whole analysis chain (recording, replay, fit, verify, report) offline against synthetic fans, in parallel with Phase 5. Phase 7 brings in the real board and is bench-first (corrected 2026-11-13: boards are plentiful, so bench time is not the scarce resource): hardware spikes open the phase, then the thinnest path to one real Arctic recording through fit, verify and report, and only then the hardening of the measuring firmware, the Go native API client and `sil fan-analyze run`. Synthetic recovery through the host firmware stays as a regression test and no longer gates real data. Phase 8 is the human-gated calibration campaign: the Arctic P12 is measured, fitted and verified on a held-out recording, closing assumption A1 (Noctua deferred to v0.3).

**Phase Numbering:**
- Integer phases (4, 5, 6): Planned milestone work, continuing from v0.1.0 (last phase 3.1)
- Decimal phases (5.1, 5.2): Urgent insertions (marked with INSERTED)

Decimal phases appear between their surrounding integers in numeric order.

- [x] **Phase 4: Fan Model v2** - Nonlinear up/down curves, start/stop and coast-down, quantised noisy tach, airflow and power, on an explicit `fan.toml` schema 2 with provenance; schema 1 unchanged (completed 2026-11-11)
- [x] **Phase 5: Fault Injection** - Stuck, frozen, late/no start, tach faults, unplug/replug and degraded fans, switched at runtime from CLI/JSON and the web page, visible in status, watch and the scopes (completed 2026-11-12)
- [x] **Phase 6: fan-analyze Offline Core** - Versioned recordings, model replay, fit to schema 2, held-out verify verdict and a self-contained `report.html`, working end to end on synthetic fans with no hardware (synthetic bands and tolerance are regression checks, not acceptance of real fans) (completed 2026-11-14)
- [x] **Phase 7: Measuring Firmware and Board Link** - Bench-first: hardware spikes, a first real Arctic recording through fit, verify and report, then the fail-safe Rev 4.0 (ESP32-C6) measuring firmware, Go native API client and `sil fan-analyze run`; synthetic-fan recovery through the host firmware as a regression test (completed 2026-12-06)
- [x] **Phase 8: Arctic P12 Calibration** - Arctic P12 measured on the real board, fitted, verified on a held-out recording within the stated tolerance and promoted into the library; A1 closed

## Phase Details

### Phase 4: Fan Model v2

**Goal**: A simulated fan behaves like a real one: separate up and down duty→RPM curves, distinct start and stop thresholds with start delay and coast-down, a tach that quantises and jitters like the firmware's `pulse_counter` window, and airflow and power from datasheet values. All of it is driven by an explicit `fan.toml` schema 2 with per-value provenance, while every v0.1.0 fan file still behaves exactly as before.
**Mode:** mvp
**Depends on**: v0.1.0 (Phase 3.1); first phase of this milestone
**Requirements**: MODEL-05, MODEL-06, MODEL-07, MODEL-08, MODEL-09, MODEL-10, MODEL-11, MODEL-12
**Gate**: none (offline, automated; no hardware)
**Research**: standard patterns. One in-phase check (spike S7): confirm that the 30 rpm steps from the Go pulse accumulator survive the firmware's 1 s mean; analytic quantisation is the fallback
**Open assumption (A11, to be confirmed on hardware in Phase 7/8)**: 30 rpm per pulse assumes that Rev 3.3 counts its tach like Rev 1.0-3.1 (`pulse_counter` with `multiply: 0.5`, `update_interval: 1s`). The Rev 3.3 hardware YAML read at plan revision (2026-11-10) has no `pulse_counter`. The sim side follows `sim_sensor.h` (1 s time-weighted mean), and the board constants are single values in `internal/model`. Phase 7 measures on Rev 4.0 (ESP32-C6, 07-CONTEXT D-05), whose hardware package uses the same convention (`pulse_counter`, `multiply: 0.5`, `update_interval: 1s`); spikes S0 and S1 confirm it on the board (D-07).
**Success Criteria** (what must be TRUE):
  1. With a schema 2 fan on a port, sweeping duty up and then down through the firmware's fan entity shows RPM in `sil status` and `sil watch` following the fan's separate up and down curves: monotone in each direction, interpolated between table points, and different on the way down than on the way up at the same duty.
  2. From standstill the fan stays at 0 rpm until duty reaches its start duty (at or above it; amended 2026-11-11 at plan revision), then spins up after its start delay; once running it keeps turning down to its lower stop duty and below that coasts to 0 with its own dynamics. A fan marked "never stops" holds its floor RPM at 0 % duty.
  3. The RPM the firmware reports (and Home Assistant shows) moves in the fan's pulse quantisation steps (30 rpm per pulse at ppr 2), shown by a defined step signature (amended 2026-11-10 at plan revision). With a noise-free tach at a steady speed between pulse-grid points, the firmware's 1 s readings average to the speed within 5 rpm, spread at least 12 and at most 90 rpm peak to peak, and split around their mean with at least a quarter of them on each side; an unquantised tach would show one constant value. In the hermetic emulation of the firmware window without arrival jitter, every reading lies on the 30 rpm grid or on one phase-offset copy of it (at most three residues modulo 30, one of them 0). The noise is seeded, with the amplitude set in `fan.toml` (`noise_rpm`, the standard deviation of a 1 s reading), and two runs with the same seed and duty sequence give identical traces even when tick timing differs. The sim-bus protocol is still version 1, and the contract test shows the firmware-visible steps.
  4. Each port shows airflow (m³/h, ∝ RPM) and power (W, ∝ RPM³) derived from the fan's datasheet values in `sil status`, `sil watch` and on the web page.
  5. Every v0.1.0 schema 1 `fan.toml` loads and behaves exactly as in v0.1.0 (amended 2026-11-10 at plan revision). The shipped files become schema 2 (D-01), and the v0.1.0 files live on byte for byte as hash-pinned fixtures in `testdata/fans-v0.1.0`. The existing v0.1.0 test assertions pass unchanged against those pinned fixtures (D-02). A schema 2 file with an unknown key is rejected with its file:line:col, and `sil fans` lists each fan's schema version and the provenance (assumed / datasheet / measured / unobservable) of every value.

**Plans**: 10/10 plans complete (8 waves: 01 → 02 ∥ 03 → 04 ∥ 05 → 06 → 07 → 08 → 09 → 10)

Plans:
**Wave 1**
- [x] 04-01-PLAN.md — Tracer: a schema 2 curve fan from fan.toml drives a port through model.Plant and the engine; separate up/down curves; strict v2 loader with provenance

**Wave 2** *(blocked on Wave 1 completion)*
- [x] 04-02-PLAN.md — Start delay, immediate stop, coast tau, never-stops form; frozen v0.1.0 differential test and pinned v0.1.0 fixtures
- [x] 04-03-PLAN.md — `sil fans` shows schema and per-value provenance (JSON + stderr summary/--verbose); loader errors located per table, tach/datasheet/measured tables (measured tolerance carries provenance)

**Wave 3** *(blocked on Wave 2 completion)*
- [x] 04-04-PLAN.md — Pulse-accumulator tach in the bus frames, keyed-hash seeded noise (amplitude = std of a 1 s reading), spike S7a with the step signature, math/rand lint
- [x] 04-05-PLAN.md — `sil up --seed`: seed through spec.json to every plant, sim.seed in status, run.json, kept across restarts

**Wave 4** *(blocked on Wave 3 completion)*
- [x] 04-06-PLAN.md — tach_rpm (1 s gate reading; the 1 s shaft mean for an ideal tach), airflow_m3h and power_w in status, watch and history (null when unknown)

**Wave 5** *(blocked on Wave 4 completion)*
- [x] 04-07-PLAN.md — Page: stepped tach trace, TACH RPM / AIRFLOW / POWER readouts (`—` for null), parity and layout tests

**Wave 6** *(blocked on Wave 5 completion)*
- [x] 04-08-PLAN.md — Shipped fans rewritten as schema 2 with provenance and 20 rpm tach noise; exact tests pinned to v0.1.0 fixtures; schema 2 library and typo checks on a default `sil up`

**Wave 7** *(blocked on Wave 6 completion)*
- [x] 04-09-PLAN.md — e2e acceptance on the shipped library through the real firmware: up/down curves, start at start duty after the delay, coast, never-stops floor, loads and tach in status (split from 04-08 at plan revision iteration 2)

**Wave 8** *(blocked on Wave 7 completion)*
- [x] 04-10-PLAN.md — Spike S7b in the contract test (firmware-visible steps with the step signature via aioesphomeapi); real-bench page check; README; all gates

**UI hint**: yes

### Phase 5: Fault Injection

**Goal**: Developer can break a simulated fan the ways real fans break, switch each fault on and off at runtime from the CLI, the JSON API and the web page, and see when and where it was active, under fixed lifecycle rules that never leave a stale fault behind
**Mode:** mvp
**Depends on**: Phase 4
**Requirements**: FAULT-02, FAULT-03, FAULT-04, FAULT-05, FAULT-06, FAULT-07, FAULT-08, FAULT-09, FAULT-10, FAULT-11
**Gate**: none (offline, automated; no hardware)
**Research**: standard patterns. Extracting the supervisor's shared `applyChange` path must keep the Phase 3.1 Set/SimRestart concurrency fixes intact
**Success Criteria** (what must be TRUE):
  1. `sil fault set <port> <kind>` makes the firmware see the fault on that port: stuck/blocked (0 rpm at any duty), frozen (RPM held at its current value), late start (raised start duty, longer start delay), no start from standstill, and degraded (lower max RPM, slower response, with the given parameters).
  2. Tach and wiring faults behave like the real failure. A dead tach reports 0 rpm while the fan keeps spinning (airflow and power stay non-zero), wrong ppr scales the firmware's RPM by ppr/2, and intermittent pulse loss drops counts. An unplugged fan shows no RPM and no load, and replugging restores it.
  3. `sil fault set/clear/list` and the matching JSON API rows (new `control.Operations` entries, covered by the existing parity and CSRF checks) set, clear and list faults per port. Refused input (unknown kind, bad port, out-of-range parameter) answers with a registered error code. Active faults appear in `sil status`, and every change emits a `fault` event in `sil watch`.
  4. Faults follow the fixed lifecycle: kept across `sil fw restart`, cleared by `sil sim restart` and `sil down`, and cleared with a `fault` event when that port's fan is swapped.
  5. On the web page the developer sets and clears faults per port through the same API the CLI uses, and each port's uPlot scope marks the intervals in which a fault was active on that port.

**Plans**: 11/11 plans complete (6 waves: 01 → 02 ∥ 04 ∥ 08 → 03 ∥ 05 ∥ 09 → 10 ∥ 11 → 06 → 07)

Plans:
**Wave 1**
- [x] 05-01-PLAN.md — Tracer: `sil fault set 1 stuck` end to end to the real firmware (FaultKinds table, Plant overlay, engine fault op and `fault` events, status faults, the `fault.set` LAN row, `applyChange` extracted from Set as its own no-behaviour-change commit; faults engine-only, set refused in a restart gap; 13 files accepted by the maintainer as the first tracer)

**Wave 2** *(blocked on Wave 1 completion)*
- [x] 05-02-PLAN.md — Model behaviour of frozen, no_start, late_start, degraded, unplugged (D-11 airflow/power) and tach_dead, wrong_ppr, intermittent (own hash domains; seeded per-gate jitter on ideal-tach fans), checked through Engine.Do to the firmware's frames
- [x] 05-04-PLAN.md — Lifecycle: fan swap, sim restart, down and engine death clear faults with reasoned events; fw restart keeps them
- [x] 05-08-PLAN.md — `sil fault clear` (kind/port/all, no-op in a restart gap) and `sil fault list` (catalog plus active faults) with their LAN rows, on the 05-01 path

**Wave 3** *(blocked on Wave 2 completion)*
- [x] 05-03-PLAN.md — Refused input and edge cases of the fault API: registered codes, param boundaries from the table, set/update/replace/no-op replies, clear forms, restart gap, shutdown, concurrency with Set/SimRestart, JSON bodies, CLI grammar and help
- [x] 05-05-PLAN.md — Page key bank (Tek front panel): catalog-built keys lit only from server state, unlit press sets with defaults, every key-state style, 1278x1308 and 2560x1305 layout baselines, parity
- [x] 05-09-PLAN.md — Exact fault history: `faults`, `faults_at_start` and `faults_from` (the window start) in `sil history` for every window, fault events kept by time (300 s) with a base fold, `fault_history_full` safety valve

**Wave 4** *(blocked on Wave 3 completion)*
- [x] 05-10-PLAN.md — The key bank's E1 states: pending, refused, catalog unavailable/empty, stale, zero-one-many, long labels, wrapping groups
- [x] 05-11-PLAN.md — Scope fault marks (wash, lanes, flags) from live events and the exact history, equal after a reload, independent of the menu

**Wave 5** *(blocked on Wave 4 completion)*
- [x] 05-06-PLAN.md — Parameter side menu (Apply in place, Clear) on a lit key

**Wave 6** *(blocked on Wave 5 completion)*
- [x] 05-07-PLAN.md — Acceptance through the real firmware for every kind, lifecycle through real restarts, real-page check, README, all gates

**UI hint**: yes

### Phase 6: fan-analyze Offline Core

**Goal**: The whole analysis chain (recording, replay, fit, verify, report) works offline against synthetic fans, so Phase 7 can feed it real recordings from the first bench session on (reworded 2026-11-13; see the scope correction below)
**Mode:** mvp
**Depends on**: Phase 4 (can run in parallel with Phase 5)
**Requirements**: ANLZ-02, ANLZ-03, ANLZ-04, ANLZ-05, ANLZ-06
**Gate**: none (offline, automated; no hardware)
**Research**: deeper research needed. Open questions: which parameters (tau, start delay, coast-down) can be identified from counts, whether Nelder-Mead holds up (LM with numeric Jacobian as fallback), and the shared estimator plus the `max(floor, k × repeatability)` tolerance method
**Scope correction (2026-11-13, forensics report `.planning/forensics/report-20261113-2330.md`)**: this phase was planned on the premise that bench time is scarce, which is false (the maintainer has many Rev 3.3 boards). Three things follow. (a) The phase closes with the closure task of 06-12; no further seed, band or tolerance tuning on synthetic fans is planned or accepted as a gap. (b) The per-seed recovery bands (D-22, D-23, D-29) and `compare.DefaultTolerance` are regression checks of the tooling. They are not evidence about real fans, and their open items (fan2 seeds 26 and 34, thin mutant margins) are revisited on real data in Phase 7, not here. (c) `rec_schema` 1 and the two built-in plans are provisional until the first real recording in Phase 7; a change there is expected, not a regression (amends the "costly" note on D-04).
**Success Criteria** (what must be TRUE):
  1. A recording of a synthetic fan taken with the model-backed fake board is a versioned NDJSON file (sequence, device-stamped samples, metadata) that `fit`, `verify` and `report` all read offline; a recording with an unknown version or a malformed line is refused with a located error.
  2. Replaying a recording's duty sequence through the model gives the same trace, sample for sample, as the running engine on the Manual clock (one shared `model.Plant`).
  3. `sil fan-analyze fit <recording>` writes a schema 2 `fan.toml` from a template that the strict loader accepts, marks the parameters the recording cannot observe as `unobservable`, and never writes into the shipped library; for a noisy synthetic fan the fitted parameters land close to the known ones.
  4. `sil fan-analyze verify <fan.toml> <held-out recording>` prints a JSON pass/fail verdict against the stated tolerance `max(floor, k × repeatability)`. Measured and replayed series go through the same estimator, so quantisation alone never fails a run, and a deliberately wrong `fan.toml` fails.
  5. `sil fan-analyze report` writes one self-contained `report.html` (vendored uPlot inlined, no network reference) with measured vs. model plots for sweep, step and start/stop, the fitted parameters and the verdict, and it opens offline in a browser.

**Plans**: 12/12 plans complete (5 waves: 01 → 02 ∥ 03 ∥ 04 → 05 ∥ 06 → 07 → 08; gap closure from 06-VERIFICATION.md and 06-REVIEW.md, 3 waves: 09 ∥ 10 → 11 → 12)

Plans:
**Wave 1**
- [x] 06-01-PLAN.md — Tracer: `sil fan-analyze simulate` (FakeBoard on its own virtual time, default plan, versioned NDJSON recording) then `sil fan-analyze verify` (replay through model.Plant, shared estimator, rms_windowed with repeat-block repeatability, provisional tolerance, exit 0/1/2 contract); Plant.Pulses and exported cadence constants

**Wave 2** *(blocked on Wave 1 completion)*
- [x] 06-02-PLAN.md — Strict recording reader (full refusal list, caps in a fixed order, seq gaps), holdout plan and strict plan files, recorded sample period, Board-seam invariant tests, fan2 and pinned Noctua fixtures
- [x] 06-03-PLAN.md — SC2: replay equals the engine on the Manual clock (samples and rpm frames, both tach kinds); engine cadence aliases the model constants; replay and Pulses unit tests
- [x] 06-04-PLAN.md — Fit slice: fanlib.Marshal (template writer, round trip, [measured] in Params), fit core (dwell tails + isotonic, threshold scans, Nelder-Mead over replay, noise estimate, D-07 provenance, ppr warning), `sil fan-analyze fit` with the library-write guard

**Wave 3** *(blocked on Wave 2 completion)*
- [x] 06-05-PLAN.md — Full verify metric set (every steady point, threshold-adjacent ones relaxed per D-31, bias, t90, start latency, start/stop duty RMS, windowed RMS), boundary and precision contracts, hold-out flag, `--tolerance` file, D-17 mutants and tolerance calibration
- [x] 06-06-PLAN.md — Fit honesty and accuracy: flatness rule to `unobservable`, never-stops path, stop-duty profile, ramp-step tails, D-22/D-23 recovery bands on Arctic and fan2, Noctua unobservable path

**Wave 4** *(blocked on Wave 3 completion)*
- [x] 06-07-PLAN.md — `sil fan-analyze report`: self-contained, reproducible report.html (inlined uPlot, residual strips, parameters, unobservable reasons, base-vs-fitted, verdict), golden file, offline Chrome check

**Wave 5** *(blocked on Wave 4 completion)*
- [x] 06-08-PLAN.md — Chain acceptance through the CLI on Arctic, fan2 and Noctua, fitted-fan tolerance calibration, README, built-binary smoke run, all gates

**Gap closure wave 1**
- [x] 06-09-PLAN.md — Recording reader: a first line without "k" is a located recording_invalid instead of a panic for verify, fit and report (CR-01, SC1); a cmd duty that disagrees with its plan segment is refused (WR-02)
- [x] 06-10-PLAN.md — Fit: the stop duty's flatness is judged by a whole-recording profile, so the plan's stop is measured on every Arctic and fan2 seed 21..40 with no fitted value changed (W1)

**Gap closure wave 2** *(blocked on 06-10)*
- [x] 06-11-PLAN.md — Verdict and report: no-scorable-segment is recording_invalid (WR-04), start_latency has its own repeatability of 0 and a tolerance file cannot give it a k (WR-03, golden regenerated for that one cell), honest report text for unobservable values (W1)

**Gap closure wave 3** *(blocked on 06-09, 06-10, 06-11)*
- [x] 06-12-PLAN.md — --out may never be one of the command's inputs (input_write_refused, WR-01/W4); README; ANLZ-02..06 restored to Complete, review dispositions and deferred items recorded; all gates

**UI hint**: no

### Phase 7: Measuring Firmware and Board Link

**Goal**: A real fan on a real Rev 4.0 (ESP32-C6) board is recorded as early as possible, and what the recording shows shapes the rest. Hardware spikes settle the instrument design, one real Arctic P12 recording goes through the Phase 6 chain, and then the measuring firmware (fail-safe at 100 %), the Go native API client and `sil fan-analyze run` are hardened so a board can be measured safely and repeatably.
**Mode:** mvp
**Depends on**: Phase 6 (recording format, fit, verify, report)
**Requirements**: MEAS-01, MEAS-02, MEAS-03, MEAS-04, MEAS-05, MEAS-06, ANLZ-07
**Gate**: hardware + human. A real Rev 4.0 B-sample (ESP32-C6) board with a single Arctic P12 must be on the bench from the start of the phase (spikes, first flash, first recording, fail-safe checks). Boards are plentiful, so the bench is not a reason to defer any of this. The one-time toolchain fetch is the documented locality exception (accepted 2026-11-10)
**Ordering rule (2026-11-13)**: bench-first. Plan the waves as spikes, then the thinnest path to a real recording (criterion 2), then hardening (criteria 3 to 5). Nothing synthetic gates real data. Any tolerance, band, plan or format choice that Phase 6 made on synthetic fans is open to change once the first real recording exists.
**Research**: deeper research needed. Open questions: instrument design (cumulative counts first, ISR edge timestamps only if spike S1 shows counts are insufficient), ESP32-C6 PCNT unit count (answered: 4 units, 07-RESEARCH Q1) and ISR latency, device-stamped sample delivery over the native API, native API message IDs from the pinned 2026.10.1 `api.proto`, and how Rev 4.0 counts its tach (Phase 4 assumption A11: `multiply: 0.5`, 1 s window, 30 rpm per pulse)
**Board amendment (2026-11-14, 07-CONTEXT D-05)**: the bench board is a Rev 4.0 B-sample (ESP32-C6-MINI-1-N4, 4 MB, esp-idf), not a Rev 3.3 (ESP32-S2). The board wording of this phase, of Phase 8 criterion 1 and of the milestone goal names Rev 4.0 / ESP32-C6; Phase 2 and Phase 6 history is unchanged.
**Success Criteria** (what must be TRUE):
  1. The spike results from a real Rev 4.0 (ESP32-C6) board are recorded (tach count fidelity under Wi-Fi load, achievable sample rate, cold-cache ESP32-C6 (esp-idf) build, fail-safe behaviour), and the measuring firmware's design follows from them.
  2. One real Arctic P12 recording, taken on the bench through the thinnest path that works (a single fan, the maintainer present, the full preflight and abort handling not yet required), is read by `fit`, `verify` and `report`. What it shows is written down: the sample rate and format the board really delivers, the real tach noise and repeatability, and every place the v2 model or the built-in plans do not fit. The changes that follow (a `rec_schema` bump, plan timings, a model iteration as a decimal phase if needed) are made or scheduled before the hardening work builds on them.
  3. `make analyze-firmware` builds the measuring firmware (`analyze/firmware/`) through the pinned ESPHome image, and after the documented one-time toolchain fetch a rebuild with the network off succeeds. On the board, the firmware sets all fans to 100 % on boot and whenever the client disconnects, with no host attached and no flash writes.
  4. On command the board runs step, start and stop sequences itself and delivers device-timestamped, sequence-numbered tach counts at the rate the spikes established, with one stock `pulse_counter` channel alongside as a cross-check.
  5. The Go native API client (Noise only, answers keepalive pings, entities by name) passes a contract test against the host firmware `sil up` runs. `sil fan-analyze run` refuses to start unless preflight sees plausible RPM on the chosen port and 0 on the others, then runs the sweep/step/start-stop campaign and writes a recording; aborting a run at any point leaves every fan at 100 %.
  6. Synthetic fans measured against the sim, on the fake board and through the host firmware over the native API, fit back to their known parameters. This is a regression test of the chain that runs alongside the real recordings; it is not a precondition for fitting real data.

**Plans**: 17/17 plans complete (7 waves, bench-first: 01 ∥ 02 ∥ 03 → 04 ∥ 05 → 06 ∥ 13 → 07 → 08 → 09 ∥ 10 ∥ 11 → 12; gap closure from 07-VERIFICATION.md: 14 → 15 → 16 → 18, with 17 parked and conditional on the 07-16 checkpoint, not counted until it is activated; reordered 2026-11-16: harness fix and measurement first, then the maintainer decides)

Plans:
**Wave 1** *(no board)*
- [x] 07-01-PLAN.md — Tracer: portable measuring-firmware core (sequencer FIFO, batched sample lines, fail-safe) and its wire grammar pinned by vectors read by the C++ test and the Go meterline parser
- [x] 07-02-PLAN.md — Go native API client: Noise-only transport split from probe.go, golden-tested message codec, long-lived Conn (pings, disconnect, entities by name), fake server
- [x] 07-03-PLAN.md — Board.Segment seam with lookahead (D-13), 11-bit FakeBoard (`simulate --duty-bits`), G-WR-03 fix (Span.Duty is the plan duty, D-12)

**Wave 2** *(blocked on Wave 1 completion)*
- [x] 07-04-PLAN.md — Firmware-surface decision checkpoint (pin table, stock cross-check layout, ramp primitive), fan_meter ESPHome component (PCNT x4, esp_timer, ledc 11-bit, stock ISR cross-check), meter-c6.yaml, `make analyze-firmware` with cold-cache build (S3) and offline rebuild, bench README
- [x] 07-05-PLAN.md — Meter session, NativeBoard, fake measuring device, bare `sil fan-analyze run` (D-09), codes board_unreachable / board_firmware_mismatch / measurement_invalid

**Wave 3** *(blocked on Wave 2 completion; 07-06 needs board + maintainer, 07-13 runs alongside)*
- [x] 07-06-PLAN.md — First flash (human), spikes S0 (pins, ppr), S5 (duty), S6 (timing), S1 (count fidelity), S2 (rate); a named route for every firmware-changing spike outcome; 07-SPIKES.md; run defaults from S2
- [x] 07-13-PLAN.md — Firmware guards split from 07-04: `make analyze-firmware-offline-check` (MEAS-04), config lint with mutation subtests (fail-safe wiring, no flash writes, measurement defaults), pin and cross-check golden with the drift test

**Wave 4** *(blocked on Wave 3 completion; board + maintainer)*
- [x] 07-07-PLAN.md — Spike S4 on the board: fail-safe on kill, abort, silent link and power cycle (human), flash-write audit, stray connection; 07-SPIKES.md decisions (done; the power-cycle boot test S4a and the second-boot audit are deferred by the maintainer, no hardware evidence for 100 % on boot)

**Wave 5** *(blocked on Wave 4 completion; board + maintainer)*
- [x] 07-08-PLAN.md — First real Arctic P12 recording (default + holdout, plans unchanged) through fit, verify and report; 07-FINDINGS.md; scrubbed fixtures in testdata/real/; maintainer decision on dispositions (done 2026-11-15: all accepted; the F-01 gap plan is 07-14; the decimal phase 7.1 for the model iteration was inserted 2026-12-06 as Phase 07.1)

**Wave 6** *(blocked on Wave 5 completion; hardening)*
- [x] 07-09-PLAN.md — `run` hardening: abort to 100 % on every exit path, gap rule with `<out>.invalid`, stock cross-check report, preflight (D-19), bench check
- [x] 07-10-PLAN.md — Host twin of the measuring firmware (sim_bus mode count, meter-host.yaml) and the MEAS-05 contract test against `sil up`
- [x] 07-11-PLAN.md — Phase 6 review debt on real data: stop-duty profile at true minima (G-WR-01, G-IN-01), pinned rule (G-WR-02), G-IN-02..04

**Wave 7** *(blocked on Wave 6 completion)*
- [x] 07-12-PLAN.md — ANLZ-07 legs (quantised fake board, host firmware via the real `run`), README, all gates, requirements closed

**Gap closure wave 1**
- [x] 07-14-PLAN.md — F-01: verify scores a start entered from the 100 % fail-safe as a start from rest (tail rule in compare.startDuty); F-06 skip line for dropped t90 steps; CheckGaps judges segment 0 as a step from 100 %

**Gap closure wave 2** *(blocked on 07-14)*
- [x] 07-15-PLAN.md — ANLZ-07 host leg, diagnosis: reproduce the three misses from a kept recording, an offline twin and a truth-replay residual table, ending in one Side and one Branch line in 07-FINDINGS.md; branch C or D stops at a checkpoint for the maintainer

**Gap closure wave 3** *(blocked on 07-15; reordered by the maintainer on 2026-11-16 after the forensics report `.planning/forensics/report-20261116-2330.md`: the cheap, certain fix first, then one measurement, then a decision)*
- [x] 07-16-PLAN.md — ANLZ-07 host leg, harness fix and measurement (2 tasks and a decision checkpoint): `meterUp` runs the embedded schema 2 Arctic (`SIL_FAN_DIR=`, Branch C fix 1) and a guard reads the instance's own `sil status` and `sil fans` JSON, so the v0.1.0 pin cannot return unnoticed; one `make e2e-meter-recovery` run is recorded row by row with provenance in 07-FINDINGS.md and knownRecoveryMisses loses exactly the entries that run shows within band; no band, tolerance, plan, fit, replay, compare, engine, model or firmware change; ends at a checkpoint where the maintainer answers close, carry, fit-change-now or stop on the measured outcome

**Gap closure wave 4** *(conditional: parked with `status: superseded` in its frontmatter, so it is neither scheduled nor counted; it runs only on the answer `fit-change-now` at the 07-16 checkpoint, never automatically)*
- [ ] 07-17-PLAN.md — ANLZ-07 host leg, the fit change (Branch C fix 2, 2 tasks; written as 07-16 and renumbered 2026-11-16): the fit's replay enters a running-entry recording from `measure.EntryDuty`, offline twin green first with KindMeasured asserted for every judged path (`fit.ProvenanceRows`) and the test timeout raised in the same commit; real-recording tests re-pinned with a before/after record behind command gates G1 to G3 (keep-invariants, no lost passing verdict metric, no lost measurement or separation, else checkpoint with nothing committed). After `close` or `carry` it is not executed in Phase 7 and stays as the starting point of the Phase 7.1 replay-entry work (F-01 second half, on real recordings) Superseded by 07.1-01 (shared replay entry in fit, verify and report; never executed).

**Gap closure wave 5** *(blocked on the 07-16 decision; runs directly after 07-16 while 07-17 is parked, and after 07-17 when that was activated; does not run after `stop`)*
- [x] 07-18-PLAN.md — ANLZ-07 close-out per the recorded decision (2 tasks): after close records only; after carry the rows the 07-16 run still missed become named, test-pinned known items; after fit-change-now the host leg is measured once more with provenance rows judged and an empty known-miss list; then REQUIREMENTS.md (ANLZ-07 ticked only as far as measured and decided), STATE.md, deferred-items.md, 07-FINDINGS.md and the README's known state, with the F-01 replay-entry half left open with an owner

**UI hint**: no

### Phase 07.1: Model iteration and host-leg follow-ups (INSERTED)

**Goal:** Close the follow-ups Phase 7 handed over (inserted 2026-12-06 after the 07-16 decision `carry`): (1) the F-01 second half, the fit's replay entering a running-entry recording from `measure.EntryDuty`, starting from the parked 07-17-PLAN.md and judged on real recordings; (2) the carried known miss `stop.duty` of the ANLZ-07 host leg (fitted 0.05 is the base value, the stop gap is not observable), isolated and removed from `knownRecoveryMisses`; (3) the truth-verify failures on the host recording of the true Arctic (`start_duty` 0.08, `rms_windowed` 93.49) and the review warnings WR-01/WR-02 from 07-REVIEW.md.
**Requirements**: ANLZ-07 (served; no new requirement)
**Depends on:** Phase 7
**Plans:** 4/4 plans complete (3 waves, sequential: 01 → 02 → 03; one maintainer checkpoint in 03)

Plans:
- [x] 07.1-04-PLAN.md — Maintainer-directed follow-up after a bench measurement (4 tasks, inserted before the 07.1-03 close-out): default plan first rest 60 s, rest60 bench recording as a real fixture, F-02 accepted as a known limit after two honesty-gate stops, and one host-leg run on the final code (`Outcome (07.1-04): residual: tach.noise_rpm`)

**Wave 1**
- [x] 07.1-01-PLAN.md — Shared replay entry (tracer, 3 tasks): `replay.Options.Entry` and one rule `measure.ReplayEntry` used by fit, verify and report, the entered-running stage-2 stop seed, `fit.ProvenanceRows` and the kind-aware `fit.ClassifyRecovery`; the offline twin runs in `make check` against an empty allowlist with `-timeout 20m`; committed only behind the D-04 gate on the real recordings (G1, G3, start/stop G2, line check), before/after and the rms_windowed attribution in 07.1-FINDINGS.md

**Wave 2** *(blocked on Wave 1 completion)*
- [x] 07.1-02-PLAN.md — Host leg (tracer, 2 tasks): e2e switches to `fit.KnownMiss`/`fit.ClassifyRecovery` with provenance rows and an empty `knownRecoveryMisses`; one `make e2e-meter-recovery` run on that commit; truth verdict and refit provenance on the kept recording before/after; the D-03 F-04 necessity check; Outcome line; WR-01, WR-02, IN-01, IN-02 dispositioned fixed

**Wave 3** *(blocked on Wave 2 completion)*
- [x] 07.1-03-PLAN.md — Close-out (3 tasks, one checkpoint): the maintainer decides on measured evidence the F-02 residual (`f02-phase8` or `f02-accept`), the D-01 start_duty skip (`start-ack` or `start-phase8`) and, only when the D-03 necessity check recorded in 07.1-02 is open, the residual (`residual-carry` to Phase 8 or `residual-accept` as a known limit; no option creates another plan); F-05 accept and F-04 to Phase 8 with the measured share when the check reads not necessary; ANLZ-07 Complete only on a clean host leg; deferred-items, 07-FINDINGS, STATE, REQUIREMENTS, ROADMAP and analyze README updated so nothing stays owned by 07.1

### Phase 8: Arctic P12 Calibration

**Goal**: The Arctic P12 PWM PST in the fan library is measured, not assumed. Its fitted schema 2 `fan.toml` replays a held-out real recording within the stated tolerance, which closes assumption A1 and meets the milestone's done criterion.
**Mode:** mvp
**Depends on**: Phase 7
**Requirements**: CAL-01, CAL-02
**Gate**: hardware + human checkpoints: (1) bench setup, with the fan SKU recorded (repo cites ACFAN00120A, research fetched ACFAN00170A; both pages are identical, so Phase 4 deferred the SKU here, D-04 amendment) and a single fan on the chosen port; (2) preflight; (3) device-side run including the repeatability pass; (4) maintainer review of the report
**Research**: none beyond Phases 6 and 7. First contact with real fan behaviour happens in Phase 7 (criterion 2), so a model iteration is scheduled there; this phase keeps a budget of one more decimal phase in case the campaign still shows behaviour the v2 model cannot express
**Carried from 07.1**: F-04 (rate-limited acceleration, start kick, first-pulse latency, flat low end of `curve.up`; evidence in 07.1-FINDINGS.md "rms_windowed attribution" and "F-04 necessity check (D-03)": the entry explains 0.7 % (in-sample) and 0.3 % (hold-out) of a real `rms_windowed` about 2.7 times its limit, so the remainder is model form and the F-09 limit); the host-leg miss `tach.noise_rpm` (truth 20, fitted 26.7, band 6, carried in `knownRecoveryMisses` with its kind, decision `residual-carry`, 07.1-FINDINGS.md "Task 4: the host leg once on the final code"); the two t90 truth misses on the host recording (`t90_step5_0.9_0.5` 2.9, `t90_step8_0.6_0.3` 2.7 against 2.5) with F-09 (tolerance pre-registration); and, as context for the repeatability pass only, the Noctua seed 21 `tau_up` 1.178 carried in the offline test. Not carried: the F-02 residual (accepted known limit), F-05 (closed), the start-from-rest scoring (resolved by the 60 s default first rest). Decision (07.1): f02-accept start-resolved-plan-changed residual-carry (2026-12-06).
**Decision (2026-12-07, maintainer, binding): "Measure, 8.1 on fail".** Phase 8 keeps its scope: measure, fit, pre-register the tolerance, judge the held-out recording once, with no in-phase model iteration. This re-scopes how criterion 3 may be met: in Phase 8 on a PASS of that hold-out, otherwise in decimal phase 8.1. On a FAIL, CAL-02 stays open and F-04 goes to 8.1, while CAL-01 and A1 still close. The phase may then close with CAL-02 open, and its verification reports criterion 3 as not met in Phase 8 and routed to 8.1. Recorded before the hold-out (here at planning, and in 08-FINDINGS.md before r1).
**Success Criteria** (what must be TRUE):
  1. The Arctic P12 is measured on the real Rev 4.0 (ESP32-C6) board with a repeatability pass, and the tolerance (`floor` and `k` in `max(floor, k × repeatability)`) is set from that real repeatability, not carried over from the provisional synthetic `DefaultTolerance`, and recorded before the held-out recording is taken.
  2. `fans/arctic-p12-pwm-pst.toml` is replaced by the measured schema 2 file through a reviewed change (never auto-promoted). `sil fans` shows every value the campaign could observe as `measured` and the rest as `datasheet` or `unobservable`. The test suite and `make test-contract` pass with the new file, and A1 is closed in STATE.md.
  3. `sil fan-analyze verify` on a held-out recording that was not used in the fit returns pass within the stated tolerance.
  4. The maintainer checks `report.html` (measured vs. model for sweep, step and start/stop, fitted parameters, verdict) and accepts it; the Noctua NF-A12x25 entry stays marked `assumed` (CAL-03 deferred to v0.3).

**Closed by OpenSpec change `p12-pro-model` (2026-12-08).** The rest of the phase ran as that change, not as GSD plans: rich recordings c1 and c2, at most three refinement rounds scored on unseen recordings (`analyze/calibration/arctic-p12-pro-pst-ln/ROUNDS.md`; round 2 kept a second lag, rounds 1 and 3 reverted), promotion of `fans/arctic-p12-pro-pst-ln.toml` as the default and maintainer acceptance. CAL-01 complete, CAL-02 reworded and complete, A1 closed. Plans 08-03, 08-05, 08-06 and 08-07 are superseded by it.

**Plans**: 4/8 plans executed, 4 superseded by OpenSpec change `p12-pro-model` (4 waves: 01 ∥ 02 ∥ 04 ∥ 08 → 03 ∥ 05 → 06 → 07)

Plans:
**Wave 1**
- [x] 08-01-PLAN.md — Tracer (bench): P12 Pro PST LN campaign inputs committed first, fan substitution (PD-01), the "Measure, 8.1 on fail" decision and the maintainer-accepted quiet bench (in-repo 0 % holder) recorded in 08-FINDINGS.md before r1, frozen `reports/08/sil` for r1..r3, gate 2 preflight probe (blocking, stops on mismatch), real r1 → fit → verify → report, repeatability pass r2/r3 committed as fixtures; decision register PD-01..PD-10
- [x] 08-02-PLAN.md — Plain P12 kept byte for byte as synthetic truth in testdata/fans-synthetic; every analyze/replay/CLI/uitest test re-pointed
- [x] 08-04-PLAN.md — `compare.Between`, the pre-registration rule (PD-05) and `sil fan-analyze repeat`
- [x] 08-08-PLAN.md — Page, plot, lifecycle and contract-comment tests take the default fan from `fanlib.DefaultFan`; every commit green on the branch (make check, make test-ui), swap side checked by 08-03's dry run

**Wave 2** *(blocked on Wave 1 completion)*
- [~] (superseded by OpenSpec change `p12-pro-model`) 08-03-PLAN.md — e2e pin, meter tests and contract bench name their fan; swap dry run hands the library-fact list to 08-06
- [~] (superseded by OpenSpec change `p12-pro-model`) 08-05-PLAN.md — Tolerance from r1..r3 committed before the hold-out (F-09), shown beside DefaultTolerance; hold-out recorded and judged once; maintainer review of report.html (checkpoint), with a separate promote-or-hold decision on a fail

**Wave 3** *(blocked on Wave 2 completion)*
- [~] (superseded by OpenSpec change `p12-pro-model`) 08-06-PLAN.md — Reviewed promotion: fans/arctic-p12-pro-pst-ln.toml replaces the plain P12 as default; shipped-fact tests, invariant test, all gates, one commit of nine files

**Wave 4** *(blocked on Wave 3 completion)*
- [~] (superseded by OpenSpec change `p12-pro-model`) 08-07-PLAN.md — Host leg once on the final code, dispositions, A1 closed, CAL-01/CAL-02 set by the verdict; one substitution sentence in ROADMAP, REQUIREMENTS and STATE

**UI hint**: no

## Progress

**Execution Order:**
Phases execute in numeric order: 4 → 5 → 6 → 7 → 8. After Phase 4, Phases 5 and 6 are independent and may run in parallel. Phase 7 needs Phase 6, and Phase 8 needs Phase 7. Inside Phase 7 the order is bench-first: spikes, first real recording, then hardening.

| Phase | Milestone | Plans Complete | Status | Completed |
|-------|-----------|----------------|--------|-----------|
| 4. Fan Model v2 | v0.2.0 | 10/10 | Complete    | 2026-11-11 |
| 5. Fault Injection | v0.2.0 | 11/11 | Complete    | 2026-11-12 |
| 6. fan-analyze Offline Core | v0.2.0 | 12/12 | Complete    | 2026-11-14 |
| 7. Measuring Firmware and Board Link | v0.2.0 | 17/17 | Complete    | 2026-12-06 |
| 8. Arctic P12 Calibration | v0.2.0 | 4/8 (4 superseded) | Complete    | 2026-12-08 |
