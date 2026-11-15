---
phase: 07-measuring-firmware-and-board-link
verified: 2026-11-15T22:05:00Z
status: gaps_found
score: 4/6 must-haves verified
covered_files: [".planning/phases/07-measuring-firmware-and-board-link/07-01-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-01-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-02-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-02-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-03-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-03-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-04-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-04-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-05-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-05-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-06-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-06-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-07-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-07-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-08-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-08-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-09-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-09-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-10-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-10-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-11-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-11-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-12-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-12-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-13-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-13-SUMMARY.md", "Makefile", "README.md", "analyze/README.md", "analyze/firmware/build.sh", "analyze/firmware/components/fan_meter/__init__.py", "analyze/firmware/components/fan_meter/backend_pcnt.cpp", "analyze/firmware/components/fan_meter/backend_sim.cpp", "analyze/firmware/components/fan_meter/fan_meter.cpp", "analyze/firmware/components/fan_meter/fan_meter.h", "analyze/firmware/components/fan_meter/meter_core.h", "analyze/firmware/meter-c6.yaml", "analyze/firmware/meter-common.yaml", "analyze/firmware/meter-host.yaml", "analyze/firmware/secrets.example.yaml", "analyze/firmware/vectors/meter_lines.tsv", "components/sim_bus/__init__.py", "components/sim_bus/sensor.py", "components/sim_bus/sim_sensor.cpp", "components/sim_bus/sim_sensor.h", "internal/analyze/fit/bands.go", "internal/analyze/fit/curves.go", "internal/analyze/fit/fit.go", "internal/analyze/fit/identify.go", "internal/analyze/measure/fakeboard.go", "internal/analyze/measure/gaps.go", "internal/analyze/measure/measure.go", "internal/analyze/measure/meter.go", "internal/analyze/measure/native.go", "internal/analyze/measure/plan.go", "internal/analyze/measure/preflight.go", "internal/analyze/meterfake/meterfake.go", "internal/analyze/meterline/meterline.go", "internal/analyze/recording/recording.go", "internal/analyze/report/report.go", "internal/apiclient/apiproto/apiproto.go", "internal/apiclient/apitest/server.go", "internal/apiclient/conn.go", "internal/apiclient/probe.go", "internal/apiclient/transport.go", "internal/apperr/codes.go", "internal/cli/analyze.go", "internal/cli/analyze_report.go", "internal/cli/analyze_run.go", "tests/cpp/stubs/esphome/components/sensor/sensor.h", "tests/cpp/stubs/esphome/core/component.h", "tests/cpp/stubs/esphome/core/defines.h", "tests/cpp/stubs/esphome/core/log.h", "tests/cpp/test_meter_core.cpp", "tests/cpp/test_sim_count.cpp"]
covered_digest: "v2:sha256:1bed1eb7a4cf83789a6384ed956f745c3b7dfaffc30318dcd915e83124dab5bf"
behavior_unverified: 0
overrides_applied: 1
overrides:
  - must_have: "SC3 hardware clause: the firmware sets all fans to 100 % on boot, with no flash writes on a second boot (S4a, TestBenchFailsafeBoot, and the second-boot flash audit)"
    reason: "Two bench attempts were void (no measurement). The maintainer decided, verbatim, 'Not at the board. Mark as permanent deferred' (07-07, 2026-11-15; 07-SPIKES.md 'S4a: deferred', deferred-items.md). The boot logic itself is exercised by behavioral tests (C++ core test empty_core_holds_100 and boot_fs_event, host twin e2e); what has no measurement is the physical board, including RESEARCH A3-BOOT (a floating PWM line on a 4-wire fan before setup runs). Transcribed by the verifier from the recorded maintainer decision, not a new approval. The milestone audit must list this clause as met by code path, unit tests and guards only."
    accepted_by: "maintainer (recorded decision of 07-07, transcribed by the verifier)"
    accepted_at: "2026-11-15T00:00:00Z"
gaps:
  - truth: "SC6 / ANLZ-07: synthetic fans measured against the sim, on the fake board and through the host firmware over the native API, fit back to their known parameters"
    status: failed
    reason: "The fake-board legs pass (TestRecoveryBands, TestRecoveryBandsQuantised). The host-firmware leg (make e2e-meter-recovery, synthetic Arctic seed 21 through meter-host.yaml and the real run command) misses three values against the unchanged Phase 6 bands: dynamics.coast_tau_s 6 -> 2.53 (band +/-0.9), start.delay_s 0.4 -> 0.104 (+/-0.2), tach.noise_rpm 20 -> 0 (+/-6). The maintainer chose 'Gap item + diagnostic' and left ANLZ-07 Partial in REQUIREMENTS.md; no later phase covers it (Phase 8 is CAL-01/02), so it cannot be deferred under Step 9b. The verifier did not re-run this 25-minute opt-in leg; the result is taken from 07-12-SUMMARY.md and 07-FINDINGS.md 'Host leg of ANLZ-07'."
    artifacts:
      - path: "components/sim_bus/sim_sensor.cpp"
        issue: "SimCountSensor integrates whole-pulse 50 ms engine frames piecewise-constant and the 5 ms host loop samples the count; hypothesis (not confirmed) that this aliases against the 50 ms grid, smearing the coast tail and first-pulse latency and flattening jitter so noise fits 0"
      - path: "e2e/meter_recovery_test.go"
        issue: "knownRecoveryMisses carries the three misses as 'known (gap item)'; the list must be emptied when the leg passes"
      - path: "analyze/firmware/meter-host.yaml"
        issue: "sampling and update_interval of the host twin are part of the suspected frame/sample alignment"
    missing:
      - "Diagnose the host twin's count path (SIL_E2E_KEEP_DIR=<dir> make e2e-meter-recovery keeps the recording; fit it offline; change the host loop interval or frame period and watch coast tau, start delay and noise move)"
      - "Make the host leg pass the unchanged Phase 6 bands (no band widened) and empty knownRecoveryMisses, then tick ANLZ-07 in REQUIREMENTS.md"
  - truth: "SC2: the changes that follow from the first real recording are made or scheduled before the hardening work builds on them"
    status: partial
    reason: "The recording was taken and read by fit, verify and report, and 07-FINDINGS.md writes down the format, the noise and every misfit (verified). Of the follow-ups: F-07 was made (07-09), F-02's rule was fixed (07-11) but the real start.duty and stop.duty are still written unobservable stand-ins; F-01 (fix-now: compare.startDuty scores the real recording's start as the first ramp step because the first rest is entered from the 100 % fail-safe, so verify fails start_duty at 0.08 in-sample and 0.07 hold-out) is neither fixed nor planned; Phase 7.1 (F-04/F-05 model iteration) is not in ROADMAP.md. Both exist only as STATE.md Pending Todos and deferred-items.md entries. The maintainer accepted these routes ('Accept'), so this gap is exactly the F-01 gap plan and the Phase 7.1 insertion they asked for."
    artifacts:
      - path: "internal/analyze/compare"
        issue: "startDuty flags a fan 'running before the ramp_up' on the 13 pulses of the first 0.23 s after the 100 % fail-safe (07-FINDINGS F-01); the 07-09 preflight makes this the normal entry for every real run"
      - path: ".planning/ROADMAP.md"
        issue: "no Phase 7.1 entry; F-01 gap plan not in the Phase 7 plan list"
    missing:
      - "F-01 gap plan (/gsd-plan-phase 7 --gaps): judge 'running' on the tail of the first rest and/or start the replay from the recording's first state; a skipped line for t90 steps dropped under MinStepRPM (F-06) may ride on it; in measure.CheckGaps take segment 0's previous duty as 1.0 (07-09 note)"
      - "Insert decimal phase 7.1 (/gsd-phase) for F-04 and F-05; answer the open F-02 question (real start.duty and stop.duty still unobservable because Identify treats a clamped probe side as flat)"
deferred:
  - truth: "F-03: the shipped profile fans/arctic-p12-pwm-pst.toml is the plain P12, not the bench fan (P12 Pro PST LN, ACFAN00343A/350A); the real fit must not be promoted"
    addressed_in: "Phase 8"
    evidence: "Phase 8 SC2: 'fans/arctic-p12-pwm-pst.toml is replaced by the measured schema 2 file through a reviewed change'; Phase 8 gate (1): 'with the fan SKU recorded'"
  - truth: "F-09: rms_windowed and duty rms limits are not reachable on a real fan; tolerance must be set from real repeatability"
    addressed_in: "Phase 8"
    evidence: "Phase 8 SC1: 'the tolerance (floor and k) is set from that real repeatability, not carried over from the provisional synthetic DefaultTolerance, and recorded before the held-out recording is taken'"
---

# Phase 7: Measuring Firmware and Board Link Verification Report

**Phase Goal:** A real fan on a real Rev 4.0 (ESP32-C6) board is recorded as early as possible, and what the recording shows shapes the rest. Hardware spikes settle the instrument design, one real Arctic P12 recording goes through the Phase 6 chain, and then the measuring firmware (fail-safe at 100 %), the Go native API client and `sil fan-analyze run` are hardened so a board can be measured safely and repeatably.
**Verified:** 2026-11-15T22:05:00Z
**Status:** gaps_found
**Re-verification:** No, initial verification

## Verdict in one paragraph

The substance of the phase exists and works: real code, real hardware data, real passing tests. The measuring firmware, the Noise-only Go client, `run` with preflight, gap rule and abort-to-100 %, the host twin and its contract test, the offline firmware rebuild and two committed real recordings that go through fit, verify and report are all present and exercised. Two things keep this from `passed`. (1) SC6 / ANLZ-07 is not met on its host-firmware leg (three known misses, a maintainer-chosen gap item). (2) SC2's "made or scheduled" follow-through is only recorded as Pending Todos: the F-01 fix-now has no plan and decimal phase 7.1 is not in the roadmap. The S4a boot deferral is carried as an override and is stated loudly below; it is not hidden.

## Goal Achievement

### Observable Truths (ROADMAP success criteria; PLAN must_haves added no weaker scope)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | Spike results from a real Rev 4.0 board are recorded (tach count fidelity under Wi-Fi load, sample rate, cold-cache build, fail-safe behaviour) and the firmware design follows | VERIFIED | `07-SPIKES.md` S0..S6 hold measured numbers from the board: S1 PCNT vs stock 0.012 % idle / 0.006 % load, 0 leaked counts; S2 seven (period, batch) pairs, 0 holes in 47,840 records, chosen 50 ms x 10 and `run` defaults follow (`RunCmd` 50/10); S3 cold build 365 s, offline rebuild 5 s; S4b/c/d, stray, flash audit on the board; S5 11-bit ledc exactly 25000 Hz; S6 switch spacing 999980..1000323 us. Decisions section ties design choices to spikes (counts sufficient so MEAS-07 stays out). Honest limits are written down: ping flood not applied (no raw-socket capability), ports 2..4 unpopulated, S4a boot not measured (see SC3) |
| 2 | One real Arctic recording is read by `fit`, `verify`, `report`; what it shows is written down; the resulting changes are made or scheduled before hardening builds on them | PARTIAL (gap) | Core met: `testdata/real/arctic-p12-{default,holdout}-r1.ndjson` sha256 equals `testdata/real/README.md` (09c57e3b..6528, d6705e1a..55b6). Independent check: 24100 and 22700 samples, `seq` contiguous (0 holes), cumulative counts monotone, every `cmd` duty an exact k/2047, spacing p50 49.999 / 50.000 ms. `TestRealRecordings` (fit, verify both, report with hold-out) and `TestRealFixturesScrubbed` pass. `07-FINDINGS.md` records delivered rate/format, repeatability (steady 2.45 rpm, rms 11.39), F-01..F-10, rec_schema (stays 1) and plan-timing decisions. Follow-through is not complete: F-01 (fix-now) unfixed and unplanned, Phase 7.1 not inserted, F-02 residual open (gaps frontmatter) |
| 3 | `make analyze-firmware` builds `analyze/firmware/` through the pinned image, an offline rebuild succeeds; on the board all fans go to 100 % on boot and on client disconnect, with no host attached and no flash writes | VERIFIED (override: boot on hardware) | Build: I ran `make analyze-firmware-offline-check ANALYZE_SECRETS=example` here: `--network none`, staged config changed, "Successfully compiled program", 4.3 s, `firmware.factory.bin`/`ota.bin` created, flash 48.2 %, working tree unchanged; `TestBuildScript` pins `bridge` only while the toolchain cache is absent. Cold-cache 365 s is from S3 (not re-run: 3 GB fetch). Disconnect: `on_client_disconnected` with `state_subscription_only` guard in `meter-common.yaml` calls `FanMeter::failsafe("disconnect")`, which writes ports 1..4 to max in `meter_core.h`. Hardware: kill -9 gives `fs=disconnect` 103 ms after the last record and applied level `k` at max 97 ms after it (limit 3 s); X gives `fs=abort`, k at max 80 ms (limit 2 s); silent link `fs=disconnect` 143.6 s (limit 155 s); stray connection: no duty change, no fail-safe. Host twin: `TestMeterHostFailsafe` and `TestMeterStrayConnection` pass here. No flash writes: no `fan:`, `restore_value true`, `restore_mode` or `globals` (TestFirmwareConfig mutation subtests pass), first-boot-era audit 0 written over 190 log lines. Boot: see "S4a / boot clause" below; carried as an accepted override |
| 4 | On command the board runs step/start/stop sequences itself and delivers device-timestamped, sequence-numbered counts at the established rate, with one stock `pulse_counter` alongside as cross-check | VERIFIED | Device owns dwell timing (S6, +0.32 ms / -0.02 ms; recordings: dwell equals plan to 0.6 ms). Samples `<seq>,<t_us>,<seg>,<k>,<n1..n4>` at 50 ms x 10, 0 holes in both real recordings (my check above). Grammar pinned by `analyze/firmware/vectors/meter_lines.tsv`, read by `tests/cpp/test_meter_core.cpp` (140 passed, run here) and by `meterline` Go tests. Stock `pulse_counter` on port 1 in `meter-c6.yaml`; S1 agreement 0.006..0.08 %. Accepted deviation: ramps are host-walked 1 % stairs of device-timed steps (D-13 amendment, plan-check 2026-11-14; 07-FINDINGS keeps the stairs). The stock cross-check in a full-plan `run` has not been shown on hardware (the bench plan had no `top` segment, result `[]`); unit and integration tests cover it |
| 5 | Go client (Noise only, answers pings, entities by name) passes a contract test against the host firmware; `run` refuses without plausible RPM on the chosen port and 0 on the others, runs the campaign, writes a recording; abort at any point leaves every fan at 100 % | VERIFIED | `internal/apiclient/transport.go` never falls back to plaintext (plaintext answer is `plaintext_api`); `conn.go:316` answers `PingRequest`; `DialMeter` finds the four meter entities and a stock sensor by name. Run here: `TestMeterContract` (164 s), `TestMeterHostRun`, `TestMeterHostFailsafe`, `TestMeterStrayConnection` pass against `sil up` with the host firmware. `analyze_run.go`: deferred `board.Abort` registered right after `NewNativeBoard` and before `Preflight`, own context and budget; `Preflight` polls to a settled reading (F-07), judges the band and requires 0 counts on the other ports; gap rule writes `<out>.invalid`, never `--out`, on a lossy run. `internal/cli` (247 s) and `internal/analyze/...` pass, including `TestFanAnalyzeRunAbort`, `TestFanAnalyzeRunDeadLink`, preflight and gap tests. Hardware (executor log of the one `TestBenchRun`, not re-run by me, no board access): port 1 reads 2008 rpm in 1260..2340, empty port 2 refused with nothing written, SIGINT: 60 of 60 records within 3 s at the full applied level |
| 6 | Synthetic fans measured against the sim, on the fake board and through the host firmware over the native API, fit back to their known parameters (regression test, not a precondition for real data) | FAILED (gap) | Fake-board legs: `TestRecoveryBands`, `TestRecoveryBandsQuantised` pass (fit package, 459 s here). Host leg misses 3 of the Phase 6 band checks (coast tau 6 -> 2.53, start delay 0.4 -> 0.104, noise 20 -> 0); the 22 curve points and all other parameters are in band. `TestMeterRecoveryKnownMisses` passes, but it only pins how the misses are classified. Bands unchanged (see prohibition P-09). Maintainer decision recorded: gap item, ANLZ-07 Partial |

**Score:** 4/6 truths verified (SC3 counted through the S4a override; SC2 partial and SC6 failed are not counted); 0 present-but-behavior-unverified.

### S4a / boot clause (override, stated plainly)

SC3 and MEAS-02 say the firmware sets all fans to 100 % on boot. **There is no hardware measurement of that.** Evidence that exists: `FanMeter::setup` at `setup_priority::HARDWARE - 1` calls `core_->boot()` before the backend starts (read in `fan_meter.cpp`); `test_meter_core.cpp` checks `empty_core_holds_100`, `boot_fs_event` and `boot_info` (passing here); `TestFirmwareConfig` keeps the YAML from adding a boot automation or a flash-writing feature; the host twin shares the same core. Evidence that does not exist: a real power cycle, the time the fan spends below full speed before `setup` runs (RESEARCH A3-BOOT, a floating PWM line on a 4-wire fan), and the second-boot flash audit (RESEARCH A4). The maintainer's one anecdote ("fan went to 100% until controller sent a signal again") is recorded verbatim in 07-SPIKES.md and is not counted as a result. The milestone audit must list this clause as not measured on hardware.

One small code observation, not a gap: `FanMeter::setup` returns early with the ports "as the outputs set them" if the backend or a text sensor is null, before `core_->boot()` (fan_meter.cpp:19). On the PCNT backend `make_backend` is a plain `new`, so this cannot occur in practice; the comment above `boot()` ("a failed allocation still leaves every port at full speed") is slightly stronger than that path.

### Maintainer decisions, judged one by one

| # | Decision | Leaves a must-have unmet? |
|---|----------|---------------------------|
| 1 | Bench fan is the ARCTIC P12 Pro PST LN (ACFAN00350A), datasheet 450-2000 rpm, 2 PPR | No for Phase 7: SC2 needs a real recording through the chain, and 2018 rpm at 100 % matches the rated 2000. It does matter downstream: the shipped `arctic-p12-pwm-pst.toml` is the plain P12 (F-03), so the real fit must not be promoted. Phase 8 SC2 and gate 1 cover it; I list F-03 as deferred |
| 2 | S4b/S4c judged on the applied level `k` within 3 s / 2 s, fan spin-up (about 10 s) recorded as a fan property | No. SC3 says the firmware sets the fans to 100 %, which is the output level `k`. It does not show that the fan reaches full speed within 3 s, and 07-SPIKES.md says so. A steady-rise check (60 rpm) is also asserted. No other limit was changed |
| 3 | S4a and second-boot flash audit permanently deferred | One clause of SC3 is not measured on hardware. Carried as the override above; not a hidden pass |
| 4 | 07-FINDINGS dispositions accepted | F-07 fixed (07-09), F-02 rule fixed (07-11) but real thresholds still stand-ins. F-01 and F-04/F-05 are accepted routes that have not been created: this is the SC2 partial gap. F-03/F-09 are deferred to Phase 8 with roadmap evidence. F-06 and F-08 are routed to Phase 8 by decision, but Phase 8's roadmap text does not name them, so I did not claim roadmap evidence for them; the Phase 8 planner must pick them up. They are findings, not Phase 7 must-haves |
| 5 | Host-twin recovery leg misses 3 parameters, bands unchanged | Yes: SC6 and ANLZ-07 are not met on that leg. Reported as the first gap. The decision to carry it as a gap item is respected: nothing was widened and the test reports the misses as known |

## Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `analyze/firmware/components/fan_meter/meter_core.h` (550 lines) | portable core: sequencer FIFO, batched sample lines, fail-safe | VERIFIED | `failsafe()` cancels the switch, clears the FIFO, writes ports 1..4 to max, then stamps `fs`; `boot()` calls it. C++ test 140 passed |
| `fan_meter.cpp`, `backend_pcnt.cpp`, `backend_sim.cpp`, `__init__.py` | ESPHome component, PCNT x4 backend, host backend | VERIFIED | wired through `meter-c6.yaml` / `meter-host.yaml`; compiled by the offline check here |
| `meter-c6.yaml`, `meter-common.yaml`, `meter-host.yaml`, `build.sh`, Makefile targets | board and host config, pinned-image build, offline check | VERIFIED | `analyze-firmware` and `analyze-firmware-offline-check` targets exist and the latter ran here |
| `pins-rev4.0b.golden`, `secrets.example.yaml`, `vectors/meter_lines.tsv` | pin drift guard, placeholder secrets, wire-grammar vectors | VERIFIED | `TestPinDrift` exists and passes; `secrets.yaml` is git-ignored and absent from the index |
| `internal/apiclient/{transport,conn,probe}.go`, `apiproto`, `apitest` | Noise-only client, long-lived Conn, codec, fake server | VERIFIED | tests pass; ping answered at `conn.go:316` |
| `internal/analyze/measure/{meter,native,preflight,gaps,measure,plan}.go`, `meterfake`, `meterline` | session, NativeBoard, preflight, gap rule, fake device, grammar | VERIFIED | wired from `internal/cli/analyze_run.go`; exercised by `internal/cli` and `measure` tests |
| `internal/cli/analyze_run.go` (438 lines) | bare and hardened `sil fan-analyze run` | VERIFIED | built binary exercised: bad key path, dead board, and redaction paths return registered codes |
| `components/sim_bus/sim_sensor.{h,cpp}`, `sensor.py` | `mode: count` host twin integrator | VERIFIED (exists, wired) but see SC6: its count path is the suspected source of the 3 misses |
| `internal/analyze/fit/bands.go`, `fit.go`, `identify.go`, `curves.go` | one exported recovery check; start/stop profile rule | VERIFIED | `FlatDelta = 20` unchanged since Phase 6; band constants equal the removed test literals |
| `testdata/real/*.ndjson`, `README.md` | scrubbed real recordings | VERIFIED | hashes match; integrity checked independently (see SC2) |
| `07-SPIKES.md`, `07-FINDINGS.md` | recorded results | VERIFIED | numbers match the code and fixtures where I could cross-check them |

## Key Link Verification

| From | To | Via | Status | Details |
|------|----|----|--------|---------|
| `meter-common.yaml` `on_client_disconnected` | `FanMeter::failsafe` -> `MeterCore::failsafe` | lambda `id(meter).failsafe("disconnect")` | WIRED | guarded by `not api.connected: state_subscription_only` so a stray connection cannot trigger it; hardware and host twin both show the effect |
| `FanMeter::setup` | `MeterCore::boot` | called before `backend_->start` | WIRED | boot trigger; hardware effect unmeasured (override) |
| `analyze_run.go` | `NativeBoard.Abort` then `Close` | deferred right after `NewNativeBoard`, before `Preflight`, own context | WIRED | covers success, preflight refusal, failure and signals |
| `run` | `Preflight` -> `measure.Run` -> `CheckGaps` -> atomic `--out` | sequential; refusal and gap violation write `<out>.invalid` or nothing | WIRED | |
| `meterline` Go parser | `meter_lines.tsv` | same vector file as the C++ core test | WIRED | drift between the two sides is caught by both tests |
| `fit.CheckRecovery` | fake-board recovery tests and `e2e/meter_recovery_test.go` | one exported check | WIRED | both legs use identical bands |
| host twin `sim_bus` count sensor | engine pulse frames | `SimCountSensor` integrates `portN.rpm` | WIRED but inexact | source of the SC6 misses (hypothesis) |

## Data-Flow Trace (Level 4)

| Artifact | Data | Source | Real data | Status |
|----------|------|--------|-----------|--------|
| Recording `s` lines | `seq`, `t_us`, `n` | board PCNT samples via text sensor over the native API | yes (cumulative count since boot, `n` starts at 1,599,057, not 0) | FLOWING |
| `cmd` duties | applied duty | board-reported `k` / 2047 | yes (all exact multiples) | FLOWING |
| `run` JSON `cross_check` | stock readings | stock `pulse_counter` state stream | partly: empty `[]` on the short bench plan (no `top` segment); non-empty only in fake/host tests | STATIC on hardware for full plans, not a blocker |
| Fit/verify/report | real recording | `testdata/real` fixtures | yes | FLOWING |

## Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Build, format, vet | `go build ./...`, `make fmt-check`, `make vet` | all clean | PASS |
| C++ core, bus, sim count | `make test-cpp` | 119 / 66 / 140 / 33 passed, 0 failed | PASS |
| Phase 7 Go packages | `go test -race ./internal/apiclient/... ./internal/analyze/... ./internal/apperr/...` | all ok (fit 459 s) | PASS |
| CLI incl. run, real fixtures | `go test -race ./internal/cli/` | ok, 247 s | PASS |
| MEAS-05 contract on the host firmware | `go test -tags sil_e2e -run '^(TestMeterHostRun\|TestMeterContract\|TestMeterHostFailsafe\|TestMeterStrayConnection\|TestMeterRecoveryKnownMisses)$' ./e2e/` | ok, 262 s; `TestMeterRecovery` skipped (opt-in) | PASS |
| MEAS-04 offline rebuild | `make analyze-firmware-offline-check ANALYZE_SECRETS=example` | exit 0, 4.3 s, `--network none` | PASS |
| Regression, Phases 4-6 areas | all other packages; `internal/engine` and `internal/supervisor` alone with `-race -p 1` | all ok | PASS |
| Bench tests without env | `go test -run TestBench` | all SKIP | PASS |
| Host leg of ANLZ-07 | `make e2e-meter-recovery` | not run by me (25 min, opt-in); recorded as 3 misses | NOT RE-RUN |

The timing flakes in `deferred-items.md` (engine, supervisor, `TestFanAnalyzeRunDeadLink`, `TestMaxHold`) did not reproduce: engine and supervisor passed in isolation, and `TestFanAnalyzeRunDeadLink` passed in the full `internal/cli` run. They remain load-sensitive and untriaged; this is consistent with the log, not an excuse for them.

## Probe Execution

No `probe-*.sh` scripts are declared by Phase 7 plans and none exist under `scripts/*/tests/`. SKIPPED (no probes).

## Requirements Coverage

All seven phase IDs appear in PLAN frontmatter and in REQUIREMENTS.md; no orphans (REQUIREMENTS.md maps no other ID to Phase 7).

| Requirement | Source plans | Description | Status | Evidence |
|-------------|--------------|-------------|--------|----------|
| MEAS-01 | 07-04, 07-06, 07-07, 07-08 | Spikes on the real board, results recorded and acted on | SATISFIED (boot sub-row not measured, override) | `07-SPIKES.md`; run defaults and design follow |
| MEAS-02 | 07-01, 07-04, 07-07, 07-09, 07-13 | 100 % on boot and on disconnect, no host, no flash writes | SATISFIED for disconnect, abort, silent link, first-boot flash audit; boot clause by code path, unit tests and guards only | override; REQUIREMENTS.md already carries the note |
| MEAS-03 | 07-01, 07-03, 07-04, 07-05, 07-06, 07-08, 07-13 | On-device sequences, device-stamped sequence-numbered counts, stock cross-check | SATISFIED | SC4 |
| MEAS-04 | 07-04, 07-12, 07-13 | `make analyze-firmware` via pinned image, offline later builds | SATISFIED | offline check run here |
| MEAS-05 | 07-02, 07-05, 07-10, 07-12 | Noise-only Go client contract-tested against host firmware | SATISFIED | e2e run here |
| MEAS-06 | 07-03, 07-05, 07-08, 07-09, 07-12 | `run` preflight, campaign, recording, abort leaves 100 % | SATISFIED | SC5 (see review warnings) |
| ANLZ-07 | 07-03, 07-10, 07-11, 07-12 | Fitter recovers known parameters, fake board and host firmware | BLOCKED (partial) | host leg 3 misses; REQUIREMENTS.md already shows `[ ]` and Partial, which is correct. Do not tick it |

## Prohibitions (must_haves.prohibitions)

All ten are judgment-tier and arrived `status: unverified, flagged`. My verdicts are **non-authoritative LLM-judge verdicts**. Each carries the flag `unverified-prohibition — human review recommended`; none is silently passed. Autonomous completion therefore reads "10 flagged prohibitions, 1 with a reproduced edge-case violation".

| ID | Plan | Prohibition (short) | Verdict (non-authoritative) | Basis |
|----|------|---------------------|-----------------------------|-------|
| P-01 | 07-01 | no port below 100 % once there is no segment | holds, boot clause unmeasured | `failsafe()` on empty queue, abort, disconnect, boot; C++ `empty_core_holds_100`; hardware kill/abort/silent link |
| P-02 | 07-02 | no key in an error, log or returned value | holds as far as I could see | review confirms key length is checked before I/O and the key is in no error string |
| P-03 | 07-04 | no network in a build once the cache exists | holds | offline check ran with `--network none`; `TestBuildScript` |
| P-04 | 07-04 | no SSID, PSK, key, OTA password or address committed in `analyze/` | holds | I compared the four values in the git-ignored `secrets.yaml` against every tracked file and every `.planning`/`.gsd` file: 0 hits (counts only; values never printed). A device address cannot be checked by value; `TestRealFixturesScrubbed` covers the fixtures |
| P-05 | 07-05 | no key, address, SSID, PSK or MAC in a recording, JSON result, error, log or committed file | **partially violated on edge paths** | reproduced: `--device localhost:1` prints the resolved `[::1]:1` in the error, while a literal IP is redacted to `<device>`. Review WR-01 also shows local source endpoints in read errors; `scrub()` in `probe.go` is only `TrimSpace`, and `DialMeter`'s doc comment ("Nothing in an error names the address or the MAC") overstates it. The bench path (a literal address) is redacted. WARNING |
| P-06 | 07-05 | never fill, interpolate or re-request a missing sample | holds | holes are counted and kept; 0 holes in both real recordings; gap rule refuses rather than repairs |
| P-07 | 07-08 | fixtures are byte-identical to what `run` wrote | holds, not provable here | single commit f518f67 touched them, hashes match the README, integrity checked independently; the original run output is not kept, and the header tool string carries `+dirty` |
| P-08 | 07-09 | no run ends with a port below 100 % while the host can reach the board | holds | deferred `Abort` before `Preflight`; fresh 2 s context; unacknowledged X is reported and the board's disconnect fail-safe is the second layer. Known residual (deferred-items): with a second state-subscribed client attached the board does not run its disconnect fail-safe, which is why the explicit X matters |
| P-09 | 07-11 | do not tune FlatDelta, a band, DefaultTolerance, a seed or a plan to pass a synthetic test | holds | `FlatDelta = 20` since Phase 6; `bands.go` constants equal the literals removed from `recovery_test.go` (0.15, 0.2, 0.3, 0.01, 30/3 %, 60/10 %); `compare` production code unchanged since Phase 6 closure; no plan or seed edits found |
| P-10 | 07-12 | a synthetic result must not gate, tune or replace anything applied to real recordings | holds | real fixtures go through `fit`/`verify`/`report` in `TestRealRecordings` independent of the recovery tests; the host leg is opt-in and outside `make check` |

## Anti-Patterns Found

None of blocker class. No `TBD`/`FIXME`/`XXX`/`TODO`/`HACK`/`PLACEHOLDER` in any non-test file changed by the phase. The code-review report (77 files) found 0 critical, 5 warning, 5 info; **all ten are still `open` in `07-REVIEW-DISPOSITION.md` (none triaged)**. I confirmed these in the code:

| Finding | Severity | What I confirmed |
|---------|----------|------------------|
| WR-01 address redaction | Warning | reproduced with a hostname (see P-05) |
| WR-04 `ANALYZE_SECRETS=example` | Warning | `build.sh` copies a placeholder-key build to the same `build/firmware.factory.bin` path as a real build, unmarked |
| WR-05 PCNT count as `int` | Warning | `backend_pcnt.cpp:read_counts` stores `pcnt_unit_get_count` into an `int`; about a year to wrap at 67 pulses/s, after which every sample line is unparseable until reboot |
| WR-02, WR-03, IN-01..IN-05 | Warning / Info | read as described; not individually reproduced |

They do not make a must-have false today, but P-05 and the secret-handling ones sit directly under the phase's privacy prohibition, so triage before ship is recommended.

## Human Verification Required

None open. Hardware boot (S4a) is the only item a human could still measure, and the maintainer permanently declined it; it is carried as the override, not as a pending check. If the maintainer ever wants it closed: run `TestBenchFailsafeBoot` at the bench (instructions in its comment), power-cycle once, then `TestBenchFlashAudit`.

## Gaps Summary

1. **ANLZ-07 / SC6, host-firmware leg (blocker for the requirement).** Three parameters miss their unchanged bands through the host twin while the fake-board legs pass. The cause is between the engine's pulse frames and the firmware's count (`sim_sensor.cpp`, hypothesis not confirmed). This is a regression-test leg, so it does not gate real data (SC6 says so), but the requirement and the success criterion are literally unmet, and nothing downstream (Phase 8) covers it. It needs its own gap plan.
2. **SC2 follow-through.** F-01 (fix-now) and Phase 7.1 exist only as todos; F-02's real thresholds are still stand-ins. These are the routes the maintainer accepted, so closing them is bookkeeping plus the F-01 code fix, but until they exist "scheduled" is not true in the roadmap. Note that on the committed real recordings `verify` still fails (in-sample 5 of 35 metrics, hold-out 4 of 32), two of those from the F-01 and F-02 rule defects; that is expected and recorded, not a verifier surprise.

Both gaps map onto work the maintainer has already accepted (`/gsd-plan-phase 7 --gaps` for F-01 and the host-twin count path; `/gsd-phase` for 7.1), so routing to the gap planner matches existing intent.

Not gaps but worth a decision when planning Phase 8: the bench fan is the P12 Pro, the library file and Phase 8 text name the plain P12; F-06 and F-08 are routed to Phase 8 by decision but not named in its roadmap text; the `rec_schema 2` header fields (firmware id, batch, fan label) are deferred to Phase 8 provenance.

---

_Verified: 2026-11-15T22:05:00Z_
_Verifier: Claude (gsd-verifier)_
