# Requirements: esphome-sil

**Defined:** 2026-11-10
**Milestone:** v0.2.0 Real Fans
**Core Value:** A simulated fan controller runs closed-loop on the developer's own machine: real ESPHome firmware drives simulated fans, and the result is observable and controllable, with no hardware and no cloud.

## v0.2.0 Requirements

### Fan Model (MODEL)

- [x] **MODEL-05**: A fan's duty→RPM relation follows separate measured up and down curves (monotone, interpolated) instead of a straight line
- [x] **MODEL-06**: A stopped fan starts only at or above its start duty, after an optional start delay, and a running fan stops only below its separate stop duty (amended 2026-11-11 at plan revision: "only above" → "only at or above")
- [x] **MODEL-07**: A fan coasts down to 0 with its own dynamics when duty drops below the stop duty, and a fan marked "never stops" holds its floor RPM at 0 % duty
- [x] **MODEL-08**: `fan.toml` has an explicit `schema = 2` (curves, start/stop, dynamics, tach, datasheet, measured tables); every shipped schema 1 file still loads and behaves exactly as in v0.1.0; unknown keys stay rejected
- [x] **MODEL-09**: The RPM the firmware sees comes from a pulse accumulator with the fan's ppr, so the 1 s `pulse_counter`-style window shows the real quantisation steps (30 rpm per pulse at ppr 2); sim-bus protocol stays version 1
- [x] **MODEL-10**: RPM carries deterministic seeded noise (same seed and inputs give the same trace regardless of tick timing); noise amplitude comes from `fan.toml`
- [x] **MODEL-11**: Developer sees per-port airflow (m³/h, ∝ RPM) and power (W, ∝ RPM³) derived from datasheet values, in status, watch and the web page
- [x] **MODEL-12**: Every `fan.toml` value carries provenance (assumed / datasheet / measured / unobservable), and `sil fans` shows schema and provenance

### Fault Injection (FAULT)

- [x] **FAULT-02**: Developer can make a fan stuck/blocked (RPM 0 at any duty) or frozen at its current RPM
- [x] **FAULT-03**: Developer can give a fan a late start (raised start duty, longer start delay) or no start at all from standstill
- [x] **FAULT-04**: Developer can inject tach faults: dead tach while the fan spins, wrong ppr (firmware RPM scaled by ppr/2), intermittent pulse loss
- [x] **FAULT-05**: Developer can unplug a fan (no RPM, no load) and replug it at runtime
- [x] **FAULT-06**: Developer can degrade a fan (lower max RPM, slower response) with parameters
- [x] **FAULT-07**: Developer can set, clear and list faults per port with `sil fault set/clear/list` and the JSON API (new `control.Operations` rows); refused input gets a registered error code
- [x] **FAULT-08**: Active faults appear in `sil status`, and every fault change emits a `fault` event in `sil watch`
- [x] **FAULT-09**: Faults follow fixed lifecycle rules: cleared by `sil sim restart` and `sil down`, kept across a firmware restart, cleared (with an event) when that port's fan is swapped
- [x] **FAULT-10**: Developer can switch faults per port from the web page, which stays a pure client of the same API
- [x] **FAULT-11**: The page's uPlot scopes mark when a fault was active on that port

### fan-analyze Core (ANLZ)

- [x] **ANLZ-02**: A measurement is stored as a versioned NDJSON recording (sequence, device-stamped samples, metadata) that fit, replay and report read offline
- [x] **ANLZ-03**: Replaying a recording's duty sequence through the model gives the same trace as the running engine on the Manual clock (one shared `model.Plant`)
- [x] **ANLZ-04**: `sil fan-analyze fit` turns a recording into a schema 2 `fan.toml` (written from a template, validated by the strict loader, never auto-promoted into the library), marking unobservable parameters
- [x] **ANLZ-05**: `sil fan-analyze verify` replays a held-out recording against a fitted `fan.toml` and gives a JSON pass/fail verdict against a stated tolerance of the form `max(floor, k × repeatability)`, comparing both series through the same estimator
- [x] **ANLZ-06**: `sil fan-analyze report` writes one self-contained `report.html` (inlined vendored uPlot, no CDN) with measured vs. model plots for sweep, step and start/stop, fitted parameters and the verdict
- [ ] **ANLZ-07**: The fitter recovers known parameters from recordings of synthetic fans measured against the sim (model-backed fake board and the host firmware); kept as a regression test alongside real recordings (amended 2026-11-13: "before any real hardware is used" dropped, boards are plentiful and real data comes first in Phase 7)

### Measuring Firmware and Board Link (MEAS)

- [x] **MEAS-01**: Before the firmware is built out, short spikes on a real Rev 4.0 (ESP32-C6) board answer: tach count fidelity under Wi-Fi load, achievable sample rate, cold-cache ESP32-C6 (esp-idf) build, fail-safe behaviour; results recorded and acted on (amended 2026-11-14, Phase 7 D-05: the bench board is Rev 4.0, not Rev 3.3 / ESP32-S2)
- [ ] **MEAS-02**: A measuring firmware for the Rev 4.0 (ESP32-C6) board (`analyze/firmware/`) sets all fans to 0 % on boot, on disconnect and at end of plan; the host's stop holds 100 %; without the host and without flash writes (amended 2026-12-07, change meter-idle-zero: was 100 % on boot and disconnect)
- [x] **MEAS-03**: The measuring firmware runs step, start and stop sequences on the device and delivers fast, device-timestamped tach counts with sequence numbers; one stock `pulse_counter` channel stays as cross-check
- [x] **MEAS-04**: `make analyze-firmware` builds it through the pinned ESPHome image; the one-time toolchain fetch is a documented locality exception, later builds work offline
- [x] **MEAS-05**: A Go native API client (Noise only, answers keepalive pings, entities by name) talks to the board and is contract-tested against the host firmware `sil up` runs
- [x] **MEAS-06**: `sil fan-analyze run` preflights the board (plausible RPM on the chosen port, 0 on the others), runs a sweep/step/start-stop campaign and writes a recording; on every exit, aborted runs included, it commands 100 % (`X`) and waits for the acknowledgement before it disconnects, after which the board idles at 0 % (amended 2026-12-07, change meter-idle-zero: was "an aborted run leaves the fans at 100 %")

### Calibration Campaign (CAL)

- [x] **CAL-01**: The Arctic P12 PWM PST is measured on the real board (with a repeatability pass), fitted, and its library `fan.toml` replaced by the measured schema 2 file; assumption A1 closed. Complete (2026-12-08, OpenSpec change `p12-pro-model`): the fan on the bench is the ARCTIC P12 Pro PST LN (PD-01); `fans/arctic-p12-pro-pst-ln.toml` replaces `fans/arctic-p12-pwm-pst.toml` as the default
- [x] **CAL-02**: The fitted fan is accepted by the maintainer after bounded refinement; unseen-recording rms reported. Complete (2026-12-08, OpenSpec change `p12-pro-model`): score 66.4 rpm `rms_windowed`, the mean of the unseen c2 (70.0) and hold-out r1 (62.8) recordings, after rounds 0 to 3 (`analyze/calibration/arctic-p12-pro-pst-ln/ROUNDS.md`). Reworded from "passes `fan-analyze verify` on a held-out recording within the stated tolerance": the pre-registered tolerance no longer judges the fan

## Future Requirements

Deferred. Tracked but not in the current roadmap.

- **CAL-03**: Noctua NF-A12x25 measured and fitted, A2 closed (v0.3; entry stays `assumed`, research suggests it stops ~14 % and restarts ~18 %)
- **ANLZ-08**: Fit uncertainty (confidence intervals per parameter)
- **ANLZ-09**: Wear check: re-measure a fan and diff against its baseline
- **MEAS-07**: ISR edge-timestamp tach component (only if MEAS-01 shows counts are insufficient)
- **REAL-01**: Product modules on the sim: fan control core and curves (v0.3)
- **THERM-01**: Rack thermal model and stimulus profiles: noise, ramp, recorded lists (v0.4)

## Out of Scope

| Feature | Reason |
|---------|--------|
| Fault profile files (`fans/_faults/`), Lua | Runtime-switched faults are enough for v0.2.0 |
| Scheduled faults ("stuck at t=30 s") | Belongs to the v0.4 stimulus work |
| Measured airflow and power | Rev 3.3 has no current or airflow sensing; datasheet + fan laws |
| Plaintext native API | Noise only, matches the product |
| Pulse-level tach simulation on the sim-bus | Pulse accumulator in Go reproduces the firmware-visible quantisation without a protocol change |
| Go SVG report renderer | Inline vendored uPlot instead |
| Time factor | Not needed for v0.2.0 |

## Traceability

Which phases cover which requirements. Updated during roadmap creation.

| Requirement | Phase | Status |
|-------------|-------|--------|
| MODEL-05 | Phase 4 | Complete |
| MODEL-06 | Phase 4 | Complete |
| MODEL-07 | Phase 4 | Complete |
| MODEL-08 | Phase 4 | Complete |
| MODEL-09 | Phase 4 | Complete |
| MODEL-10 | Phase 4 | Complete |
| MODEL-11 | Phase 4 | Complete |
| MODEL-12 | Phase 4 | Complete |
| FAULT-02 | Phase 5 | Complete |
| FAULT-03 | Phase 5 | Complete |
| FAULT-04 | Phase 5 | Complete |
| FAULT-05 | Phase 5 | Complete |
| FAULT-06 | Phase 5 | Complete |
| FAULT-07 | Phase 5 | Complete |
| FAULT-08 | Phase 5 | Complete |
| FAULT-09 | Phase 5 | Complete |
| FAULT-10 | Phase 5 | Complete |
| FAULT-11 | Phase 5 | Complete |
| ANLZ-02 | Phase 6 | Complete |
| ANLZ-03 | Phase 6 | Complete |
| ANLZ-04 | Phase 6 | Complete |
| ANLZ-05 | Phase 6 | Complete |
| ANLZ-06 | Phase 6 | Complete |
| ANLZ-07 | Phase 7 | Partial: on the final code the host leg is not clean (07.1-FINDINGS.md "Goal items on the final code (07.1-04)"): `tach.noise_rpm` 26.7 against 20, band 6, out of band (kind `more than 30 % from the truth`, carried in `knownRecoveryMisses`), and two t90 truth misses on the host recording (`t90_step5_0.9_0.5` 2.9, `t90_step8_0.6_0.3` 2.7 against 2.5); `stop.duty` is measured, the other 31 rows are in band (07.1), owner Phase 8 |
| MEAS-01 | Phase 7 | Complete |
| MEAS-02 | Phase 7 | Complete (boot clause: code path and guards only, see note) |
| MEAS-03 | Phase 7 | Complete |
| MEAS-04 | Phase 7 | Complete |
| MEAS-05 | Phase 7 | Complete |
| MEAS-06 | Phase 7 | Complete |
| CAL-01 | Phase 8 | Complete (OpenSpec change `p12-pro-model`) |
| CAL-02 | Phase 8 | Complete (OpenSpec change `p12-pro-model`, reworded) |

**Coverage:**
- v0.2.0 requirements: 32 total
- Mapped to phases: 32 ✓
- Unmapped: 0

ANLZ-07 sits in Phase 7, not Phase 6: its host-firmware leg needs the Go native API client (MEAS-05). The fake-board recovery already runs in Phase 6 as the acceptance test of ANLZ-04.

MEAS-02 note (2026-11-15): "on boot" has code-path and guard evidence only (`FanMeter::setup` as the boot trigger, the 07-13 firmware YAML guards, a flash audit of the first boot with 0 writes). The hardware measurement S4a (`TestBenchFailsafeBoot`, a power cycle at the bench) and the second-boot flash audit were deferred permanently by the maintainer (07-07, 2026-11-15); the "when the client disconnects" clause is met on the host twin and by the explicit X of `run`. The milestone audit lists the boot clause as not measured on hardware.

MEAS-02 note (2026-12-07, OpenSpec change `meter-idle-zero`): the board's own fail-safes (boot, disconnect of the last subscribed client, end of the queued plan) now set every port to 0 % instead of 100 %, so an unattended bench is quiet and no idle holder process is needed. The host's stop `X` still holds 100 %, so the preflight hands over to segment 0 at full speed as before (`measure.EntryDuty`, F-01) and recordings stay comparable with the committed ones. Protocol unchanged (`proto=1`). D-18's "100 % is the idle state" is superseded by this note; the boot clause stays code-path-only on hardware as above.

ANLZ-07 note (2026-12-05): ticked on the measured legs and the maintainer's decision. The fake-board legs (TestRecoveryBands, TestRecoveryBandsQuantised, in `make check`) recover the known parameters within the unchanged Phase 6 bands. The host-firmware leg (`make e2e-meter-recovery`) was measured once after the fix (07-16): 31 of 32 rows are within band; the three earlier misses (`coast_tau_s`, `start.delay_s`, `tach.noise_rpm`) came from the e2e harness pinning SIL_FAN_DIR to the v0.1.0 fixtures, so the instance ran a different fan than the test judged against (07-15), fixed and guarded in 07-16 (`meterUp` overrides the pin and checks the instance's fan). The one remaining miss is `stop.duty`: its provenance is `unobservable` (gap 15.5 noise variances against FlatDelta 20), the value is the base's 0.05. The maintainer decided `carry` on 2026-12-05: `stop.duty` is a named known item in `knownRecoveryMisses` (owner at the time: Phase 7.1, since closed), pinned by the subtest "carried list of 07-18"; the host leg was not run again for it, and no band was widened. See 07-FINDINGS.md "Host leg after the harness fix (07-16)" and "ANLZ-07 close-out (07-18)". The F-01 replay-entry half is not part of this: fit, verify and report still replay a running-entry recording from rest; owner at the time Phase 7.1, closed by 07.1-01 (deferred-items.md and STATE.md). Update (07.1, 2026-12-06): the offline twin passes in every make check with all nine judged paths measured and an empty `twinKnown` (07.1-FINDINGS.md "Shared replay entry (07.1-01)"), the host leg judges the same paths with the kind-aware classifier and the 07-18 hand-typed subtest has ended (`fit.ProvenanceRows`, `fit.ClassifyRecovery`). One host-leg run on that code was green (32 of 32 rows, `stop.duty` measured, 07.1-02); after the maintainer-directed 60 s first rest (07.1-04) the run on the final code is residual: 31 of 32 rows, `tach.noise_rpm` carried by name and kind (maintainer decision `residual-carry`, D-06 deviation, owner Phase 8) and two t90 truth misses routed to Phase 8 with F-09. So ANLZ-07 reads Partial, not Complete, until the host leg is clean; the carried items are named misses, not recoveries within the Phase 6 bands (07.1-FINDINGS.md "Dispositions (07.1-03)").

---
*Requirements defined: 2026-11-10*
*Last updated: 2026-12-08 after OpenSpec change `p12-pro-model` (CAL-01 and CAL-02 complete, CAL-02 reworded). Before: 2026-12-06 after Phase 07.1 (ANLZ-07 Partial: host leg on the final code carries tach.noise_rpm as a named known item and two t90 truth misses, owner Phase 8; stop.duty measured; F-02 accepted as a known limit; MEAS-02, MEAS-04, MEAS-05, MEAS-06 as of 07-12)*
