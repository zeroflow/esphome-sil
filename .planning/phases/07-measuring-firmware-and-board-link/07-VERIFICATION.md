---
phase: 07-measuring-firmware-and-board-link
verified: 2026-12-05T23:55:00Z
status: gaps_found
score: 5/6 must-haves verified
covered_files: [".planning/phases/07-measuring-firmware-and-board-link/07-01-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-01-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-02-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-02-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-03-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-03-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-04-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-04-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-05-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-05-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-06-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-06-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-07-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-07-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-08-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-08-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-09-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-09-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-10-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-10-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-11-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-11-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-12-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-12-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-13-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-13-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-14-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-14-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-15-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-15-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-16-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-16-SUMMARY.md", ".planning/phases/07-measuring-firmware-and-board-link/07-17-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-18-PLAN.md", ".planning/phases/07-measuring-firmware-and-board-link/07-18-SUMMARY.md", "Makefile", "README.md", "analyze/README.md", "analyze/firmware/build.sh", "analyze/firmware/components/fan_meter/__init__.py", "analyze/firmware/components/fan_meter/backend_pcnt.cpp", "analyze/firmware/components/fan_meter/backend_sim.cpp", "analyze/firmware/components/fan_meter/fan_meter.cpp", "analyze/firmware/components/fan_meter/fan_meter.h", "analyze/firmware/components/fan_meter/meter_core.h", "analyze/firmware/meter-c6.yaml", "analyze/firmware/meter-common.yaml", "analyze/firmware/meter-host.yaml", "analyze/firmware/secrets.example.yaml", "analyze/firmware/vectors/meter_lines.tsv", "components/sim_bus/__init__.py", "components/sim_bus/sensor.py", "components/sim_bus/sim_sensor.cpp", "components/sim_bus/sim_sensor.h", "e2e/meter_recovery_diag_test.go", "e2e/meter_recovery_known_test.go", "e2e/meter_recovery_test.go", "e2e/meter_test.go", "internal/analyze/compare/metrics.go", "internal/analyze/compare/startduty_test.go", "internal/analyze/compare/t90skip_test.go", "internal/analyze/fit/bands.go", "internal/analyze/fit/curves.go", "internal/analyze/fit/fit.go", "internal/analyze/fit/identify.go", "internal/analyze/fit/recovery_test.go", "internal/analyze/measure/fakeboard.go", "internal/analyze/measure/gaps.go", "internal/analyze/measure/gaps_test.go", "internal/analyze/measure/measure.go", "internal/analyze/measure/meter.go", "internal/analyze/measure/native.go", "internal/analyze/measure/plan.go", "internal/analyze/measure/preflight.go", "internal/analyze/meterfake/meterfake.go", "internal/analyze/meterline/meterline.go", "internal/analyze/recording/recording.go", "internal/analyze/report/report.go", "internal/analyze/report/testdata/report.golden.html", "internal/apiclient/apiproto/apiproto.go", "internal/apiclient/apitest/server.go", "internal/apiclient/conn.go", "internal/apiclient/probe.go", "internal/apiclient/transport.go", "internal/apperr/codes.go", "internal/cli/analyze.go", "internal/cli/analyze_real_test.go", "internal/cli/analyze_report.go", "internal/cli/analyze_run.go", "internal/cli/analyze_run_test.go", "internal/cli/analyze_verify_test.go", "tests/cpp/stubs/esphome/components/sensor/sensor.h", "tests/cpp/stubs/esphome/core/component.h", "tests/cpp/stubs/esphome/core/defines.h", "tests/cpp/stubs/esphome/core/log.h", "tests/cpp/test_meter_core.cpp", "tests/cpp/test_sim_count.cpp"]
covered_digest: "v2:sha256:35660113d7c13f909a94df257ec5617944d28fece5de1e499214c5c9dc12e6cd"
behavior_unverified: 0
overrides_applied: 2
overrides:
  - must_have: "SC3 hardware clause: the firmware sets all fans to 100 % on boot, with no flash writes on a second boot (S4a, TestBenchFailsafeBoot, and the second-boot flash audit)"
    reason: "Two bench attempts were void (no measurement). The maintainer decided, verbatim, 'Not at the board. Mark as permanent deferred' (07-07, 2026-11-15; 07-SPIKES.md 'S4a: deferred', deferred-items.md). The boot logic itself is exercised by behavioral tests (C++ core test empty_core_holds_100 and boot_fs_event, host twin e2e); what has no measurement is the physical board, including RESEARCH A3-BOOT (a floating PWM line on a 4-wire fan before setup runs). Carried forward unchanged from the 2026-11-15 verification, transcribed from the recorded maintainer decision, not a new approval. The milestone audit must list this clause as met by code path, unit tests and guards only."
    accepted_by: "maintainer (recorded decision of 07-07, transcribed by the verifier)"
    accepted_at: "2026-11-15T00:00:00Z"
  - must_have: "SC6 / ANLZ-07 host-firmware leg: stop.duty is written measured, not unobservable, on the synthetic Arctic recorded through the host firmware (make e2e-meter-recovery); the remaining 31 of 32 recovery rows are within the unchanged Phase 6 bands"
    reason: "Measured once after the harness fix (07-16, 2026-11-16): 31 of 32 rows within band, the three earlier misses cleared, stop.duty value 0.05 equal to the truth but provenance unobservable (gap 15.5 noise variances against FlatDelta 20). The maintainer replied 'Carry' on 2026-12-05 (07-FINDINGS.md 'Decision (07-16): carry'; no 'ANLZ-07 tick (07-16): no' line). 07-18 carried stop.duty as a named known item in knownRecoveryMisses, owner Phase 7.1, and ticked ANLZ-07. Transcribed by the verifier from that recorded decision; it is the maintainer's acceptance, not the verifier's."
    accepted_by: "maintainer (recorded decision 'Carry' of 2026-12-05, 07-16 checkpoint, transcribed by the verifier)"
    accepted_at: "2026-12-05T00:00:00Z"
re_verification:
  previous_status: gaps_found
  previous_score: 4/6
  gaps_closed:
    - "SC6 / ANLZ-07 host-firmware leg: the three misses (coast_tau_s, start.delay_s, tach.noise_rpm) cleared by the 07-16 harness fix; the one residual (stop.duty provenance) carried by maintainer decision, see override"
    - "F-01 (fix-now): compare.startDuty now judges 'running' on the tail window (07-14); real recordings start_duty 0.08 -> 0.01 in-sample, 0.07 -> 0.01 hold-out; CheckGaps judges segment 0 as a step from EntryDuty"
  gaps_remaining:
    - "SC2 'scheduled': decimal Phase 7.1 is still not in ROADMAP.md"
  regressions: []
gaps:
  - truth: "SC2: the changes that follow from the first real recording are made or scheduled before the hardening work builds on them"
    status: partial
    reason: "Made: F-07 (07-09), F-02 rule (07-11), F-01 start_duty and the gap-rule entry (07-14), F-06 skipped line (07-14). Scheduled only as a todo: decimal Phase 7.1 (F-04/F-05 model iteration, now also the F-01 replay-entry half and the owner of the carried stop.duty known item) does not exist in ROADMAP.md. ROADMAP.md has no '### Phase 7.1' heading and still says the phase is 'still to be inserted with /gsd-phase' (line 219); the only schedule is STATE.md Pending Todos and deferred-items.md. The recorded maintainer decision on ANLZ-07 names Phase 7.1 as owner of an exception that therefore has no roadmap owner. The F-02 residual question (real start.duty and stop.duty still unobservable; STATE.md 'OPEN maintainer question from 07-11') is also unanswered. This is the same gap as in the 2026-11-15 verification, narrowed: its F-01 code half is closed."
    artifacts:
      - path: ".planning/ROADMAP.md"
        issue: "no Phase 7.1 entry; the carried stop.duty exception and the F-01 replay-entry half name it as owner"
    missing:
      - "Insert decimal phase 7.1 (/gsd-phase --insert 7.1) with the F-04/F-05 model iteration, the F-01 replay-entry half (starting from the parked 07-17-PLAN.md) and the removal of the stop.duty entry of knownRecoveryMisses as its goal text"
      - "Answer or fold the F-02 residual question into 7.1"
deferred:
  - truth: "F-03: the shipped profile fans/arctic-p12-pwm-pst.toml is the plain P12, not the bench fan (P12 Pro PST LN, ACFAN00343A/350A); the real fit must not be promoted"
    addressed_in: "Phase 8"
    evidence: "Phase 8 SC2: 'fans/arctic-p12-pwm-pst.toml is replaced by the measured schema 2 file through a reviewed change'; Phase 8 gate (1): 'with the fan SKU recorded'"
  - truth: "F-09: rms_windowed and duty rms limits are not reachable on a real fan; tolerance must be set from real repeatability"
    addressed_in: "Phase 8"
    evidence: "Phase 8 SC1: 'the tolerance (floor and k) is set from that real repeatability, not carried over from the provisional synthetic DefaultTolerance, and recorded before the held-out recording is taken'"
coincidental_reliance_items:
  - truth: "SC6: the host leg recovers the synthetic Arctic within the Phase 6 bands"
    reason: fixture-only
    harden: "The leg fits with Base = the truth fan, so an unobservable value is written as the truth's own number and passes the band silently. Only stop.duty is checked for provenance 'measured' (fit/bands.go). That the other eight judged paths are measured rests on one offline refit of the 07-16 recording, not on an assertion. Assert KindMeasured per judged path (fit.ProvenanceRows of the parked 07-17) or fit with a base that differs from the truth."
---

# Phase 7: Measuring Firmware and Board Link Verification Report

**Phase Goal:** A real fan on a real Rev 4.0 (ESP32-C6) board is recorded as early as possible, and what the recording shows shapes the rest. Hardware spikes settle the instrument design, one real Arctic P12 recording goes through the Phase 6 chain, and then the measuring firmware (fail-safe at 100 %), the Go native API client and `sil fan-analyze run` are hardened so a board can be measured safely and repeatably.
**Verified:** 2026-12-05T23:55:00Z
**Status:** gaps_found (one narrow gap, bookkeeping in nature, see Gaps Summary)
**Re-verification:** Yes, after gap closure 07-14, 07-15, 07-16, 07-18 (07-17 is parked, `status: superseded`, never executed, by maintainer decision `carry`)

## Verdict in one paragraph

The code goal is met and nothing regressed. The host-firmware leg of ANLZ-07 that failed on 2026-11-15 was not a host-twin defect: 07-15 found the e2e harness ran the instance on the v0.1.0 flat fan fixture, 07-16 fixed and guarded that, and the one measured run afterwards has 31 of 32 recovery rows inside the unchanged Phase 6 bands. The one miss left, `stop.duty` provenance, was carried by an explicit maintainer decision (`Carry`, 2026-12-05) as a named item. I judge SC6 / ANLZ-07 satisfied as decided, through a recorded override, and I say below plainly what that leaves open. What keeps the status from `passed` is a single item: the owner of that carried exception, decimal Phase 7.1, still does not exist in ROADMAP.md, so SC2's "or scheduled" is only true as a todo. That is the second half of the previous gap 2; its code half (F-01) is closed.

## Goal Achievement

### Observable Truths (ROADMAP success criteria; PLAN must_haves added no weaker scope)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | Spike results from a real Rev 4.0 board are recorded and the firmware design follows | VERIFIED (regression check) | `07-SPIKES.md` unchanged by the gap plans; S0..S6 numbers and the `run` defaults (50 ms x 10) as verified 2026-11-15 |
| 2 | One real Arctic recording through `fit`, `verify`, `report`; what it shows is written down; the resulting changes are made or scheduled before hardening builds on them | PARTIAL (gap) | Core still holds: `testdata/real/arctic-p12-{default,holdout}-r1.ndjson` sha256 equal `testdata/real/README.md` (09c57e3b..6528, d6705e1a..55b6, recomputed here); `07-FINDINGS.md` records format, noise, repeatability and F-01..F-10. Made since last time: F-01 `startDuty` tail rule and `EntryDuty` gap rule (07-14, code read here, `compare` and `measure` tests pass), F-06 skipped line. Not done: Phase 7.1 is not in ROADMAP.md (see gap) |
| 3 | `make analyze-firmware` builds through the pinned image, offline rebuild works; on the board all fans go to 100 % on boot and on disconnect, no flash writes | VERIFIED (override: boot on hardware) | Re-ran `make analyze-firmware-offline-check ANALYZE_SECRETS=example` here: exit 0, "Successfully compiled program". `make test-cpp`: 66 / 140 / 33 passed, 0 failed (core, grammar vectors, sim count). `TestMeterHostFailsafe` and `TestMeterStrayConnection` pass here against the host firmware. Hardware numbers (kill -9, X, silent link) are the 2026-11-15 record, not re-run (no board). Boot clause stays under the carried override |
| 4 | On-device sequences, device-timestamped sequence-numbered counts at the established rate, one stock `pulse_counter` cross-check | VERIFIED (regression check) | meter_lines.tsv vectors pass in C++ (140) and in `meterline` Go tests; both real recordings contiguous (hashes above); no firmware file changed in 07-14..07-18 (`git diff --stat 3605811..HEAD` lists no file under `analyze/firmware/` or `components/`) |
| 5 | Go client (Noise only, pings, entities by name) passes a contract test against the host firmware; `run` preflights, runs, writes a recording; abort leaves 100 % | VERIFIED | `TestMeterContract` (167 s), `TestMeterHostRun`, `TestMeterHostFailsafe`, `TestMeterStrayConnection` pass here with `sil up` on the schema 2 Arctic (guard in `meterUp`). `internal/apiclient`, `apiproto`, `apperr` and all of `internal/analyze/...` pass. `internal/cli` passes alone (58 s, second run) but is load-sensitive; see Behavioral Spot-Checks |
| 6 | Synthetic fans measured against the sim, on the fake board and through the host firmware over the native API, fit back to their known parameters (regression test, not a precondition for real data) | PASSED (override) for the host-leg `stop.duty` provenance; VERIFIED for everything else | Fake-board legs: `TestRecoveryBands` and `TestRecoveryBandsQuantised` pass here without `-race` (30 s; Arctic seed 21 quantised: tau 0.938/2.329/6.208 vs 1/2.5/6, delay 418 ms vs 400, start 0.1, stop 0.06 vs 0.05, noise 20.6 vs 20). Host leg: not re-run (25 min opt-in, as instructed); its evidence is the one 07-16 run recorded in 07-FINDINGS.md (31 of 32 rows within band). Judgement below |

**Score:** 5/6 truths verified (SC6 counted through the maintainer's recorded decision; SC3 through the S4a override; SC2 partial is not counted); 0 present-but-behavior-unverified.

### SC6 / ANLZ-07, judged as decided

What I verified in the tree rather than in the SUMMARYs:

- The cause of the three old misses is fixed in code: `e2e/meter_test.go` `meterUp` appends `SIL_FAN_DIR=` (line 172) and calls `meterFanMismatch` (line 174) against `meterFanFile(t)`, the same file `TestMeterRecovery` fits and judges against (`meter_recovery_test.go:56`). `TestMeterFanGuard` ran here and refuses the v0.1.0 pin with "fan ... is schema 1, want 2". The four host contract tests pass here on the schema 2 fan.
- No band moved: `fit/bands.go` provenance check exists for `stop.duty` only; `FlatDelta`, bands, tolerance, plan, seed, fit and replay files have no diff in the gap plans (`git diff --stat 3605811..HEAD` on non-test, non-doc files is `compare/metrics.go`, `measure/gaps.go` and the `Makefile` only, both read here; both are 07-14's, both only add checks).
- `knownRecoveryMisses` holds exactly one entry, `stop.duty` (fitted 0.05), with cause, owner and decision date in its comment. `TestMeterRecoveryKnownMisses` including "carried list of 07-18" passes here.
- The recorded measurement is internally consistent with the code: the 07-16 table lists 32 rows (7 scalar paths and 25 curve points), the bands in it equal the constants of `fit/bands.go` (tau 15 %, delay 0.2 s, ramp step 0.01, noise 30 %, curve bands), and every row is inside its band except `stop.duty`. I did not reproduce the numbers; the leg was not run.

Judgement: SC6 says synthetic fans are fit back to their known parameters on both legs. On the host leg eight of nine judged paths and all 22 curve points are recovered inside the unchanged bands (as recorded). `stop.duty` is not recovered; the fit declines to claim it (`unobservable`, written as the base's number, which happens to be the truth), which is the honest behaviour of the fit and not a wrong value. The maintainer saw exactly that row and chose `carry`. A recorded maintainer decision with a named exception is the contract this project uses for such a deviation (same mechanism as the S4a override), so I accept SC6 and ANLZ-07 as satisfied with that exception, and the tick in REQUIREMENTS.md stands. It is not a clean pass and I do not present it as one.

What remains open, plainly:

1. **`stop.duty` is unobservable on the host leg.** The cause is not isolated. The offline twin predicted it (17.5 noise variances) and the run measured 15.5, which is consistent with the fit replaying a recording from rest although the board entered it from the preflight's 100 % hold, but 07-16 states "the symptom, not its cause". The fit change that would test that (07-17) was never run.
2. **Its owner does not exist yet.** The exception is "owned by Phase 7.1"; Phase 7.1 is only a Pending Todo (the gap above). Until it is inserted, nothing schedules the removal of the `knownRecoveryMisses` entry.
3. **The host leg ran once, and not on the final tree.** The run measured commit `a19635d`; the list entry arrived later (`d171a52`) and was pinned by replaying hand-typed rows through `classifyRecovery`, not by a run (07-FINDINGS.md says so; review IN-01). The "31 of 32" in the README rests on that single run.
4. **The carried item is only loosely pinned.** Review WR-02 is right: `classifyRecovery` matches by path only, and "got worse" is `|fitted - truth| > |recorded - truth| + band`, which for this entry (truth 0.05, recorded 0.05) is 0.01. A different failure of `stop.duty` that stays within 0.01 would be reported as the same known item. I checked the code at `e2e/meter_recovery_test.go` (`classifyRecovery`) and confirm it.
5. **The offline twin cannot fail.** Review WR-01 confirmed: `hostLegOpen` is a non-empty constant, `TestRecoveryBandsHostConditions` always ends in `t.Skipf` and its failing branch is dead code; its skip text still says "branch C or D decided at the 07-15 Task 2 checkpoint". So the only regression signal for the carried item is the 25-minute opt-in leg.
6. **Provenance of the other eight judged paths is not asserted** (`coincidental_reliance_items`, fixture-only). The host leg fits with the truth as base, so an unobservable path would also pass its band. Only `stop.duty` has a provenance check. That the eight are `measured` is a refit of the 07-16 recording read into the FINDINGS table, not a test.
7. **The verify side of the same cause is visible.** On the true Arctic's own host recording, `fan-analyze verify` fails `start_duty` 0.08 (limit 0.02) and `rms_windowed` 93.49 (limit 35.24); on the v0.1.0 fan it failed only `rms_windowed` 75.6. This is the F-01 replay-entry half, open by the same owner.

### S4a / boot clause (override, unchanged)

No hardware measurement of "100 % on boot" exists; the maintainer permanently deferred it (07-07). Code path (`FanMeter::setup` calling `core_->boot()` before the backend starts), `empty_core_holds_100` and `boot_fs_event` (passing here), and the firmware-config guards are the evidence. The milestone audit must list this clause as not measured on hardware. REQUIREMENTS.md carries the same note.

## Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `analyze/firmware/**` (core, ESPHome component, c6/host YAML, build.sh) | measuring firmware, offline build | VERIFIED | untouched since the last verification; offline check re-run here |
| `internal/apiclient/**`, `internal/analyze/measure/**`, `internal/cli/analyze_run.go` | Noise client, session, preflight, gap rule, run | VERIFIED | tests pass; `gaps.go` gained `EntryDuty` (07-14), read here |
| `internal/analyze/compare/metrics.go` | start_duty tail rule, t90 skipped line | VERIFIED | `Tail(p.From, p.To, tailNominal)` at the first-ramp-up span, `reasonOutside` and the skip line present; `startduty_test.go`, `t90skip_test.go` pass |
| `e2e/meter_test.go` `meterUp`, `meterFanMismatch`, `TestMeterFanGuard` | host instance runs the truth fan, guarded | VERIFIED | ran here |
| `e2e/meter_recovery_test.go` `knownRecoveryMisses`, `classifyRecovery` | one named known item, owner and decision in comment | VERIFIED (WR-02: path-only match) | read here |
| `e2e/meter_recovery_diag_test.go` | opt-in diagnostics (07-15) | VERIFIED, opt-in | compiles under `go vet -tags sil_e2e` here; judges nothing |
| `internal/analyze/fit/recovery_test.go` `TestRecoveryBandsHostConditions` | offline twin | HOLLOW by design | always skips (WR-01) |
| `testdata/real/*.ndjson`, README | scrubbed real recordings | VERIFIED | sha256 recomputed, equal the README |
| `07-FINDINGS.md`, `07-SPIKES.md`, `deferred-items.md`, REQUIREMENTS.md notes | records | VERIFIED | match the code and test output where I could cross-check |

## Key Link Verification

| From | To | Via | Status | Details |
|------|----|----|--------|---------|
| `meterUp` | the embedded schema 2 Arctic | `env.Extra = append(..., "SIL_FAN_DIR=")` then `meterFanMismatch` | WIRED | guard refused the v0.1.0 pin when run here |
| `TestMeterRecovery` | `fit.CheckRecovery` rows then `classifyRecovery` | `fit.RecoveryRows(truth, ...)` | WIRED | the leg itself not run |
| `startDuty` | `estimate.Tail`, same function for measured and replay | tail window of the span before the first ramp_up | WIRED | |
| `measure.EntryDuty` | `CheckGaps` segment 0 | `prevDuty := EntryDuty` | WIRED | the only reader; the fit's replay does not read it yet (open, 7.1) |
| `knownRecoveryMisses.stop.duty` | Phase 7.1 | comment and STATE.md todo | NOT_WIRED to the roadmap | owner phase does not exist in ROADMAP.md |

## Data-Flow Trace (Level 4)

Unchanged from 2026-11-15 for the board and recording paths (FLOWING). New: the host-leg truth side now flows from the instance's own `sil status` / `sil fans -i` into the guard and is compared with `control.NewFanInfo` of the truth file (limit, from 07-16: no hash and no model numbers are exposed). The `cross_check` on a hardware full plan remains unshown (STATIC on the short bench plan), not a blocker.

## Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Build, vet (incl. e2e tag), format | `go build ./...`, `go vet ./...`, `go vet -tags sil_e2e ./e2e/`, `gofmt -l .` | clean | PASS |
| C++ core, bus, sim count | `make test-cpp` | 66 / 140 / 33 passed, 0 failed | PASS |
| Fake-board recovery legs | `go test -run '^(TestRecoveryBands|TestRecoveryBandsQuantised)$' ./internal/analyze/fit/` | ok, 30 s | PASS |
| Phase 7 Go packages | `go test ./internal/apiclient/... ./internal/apperr/... ./internal/analyze/...` | all ok (fit 96 s without -race) | PASS |
| Host-firmware contract and fan guard | `go test -tags sil_e2e -run '^(TestMeterHostRun\|TestMeterContract\|TestMeterHostFailsafe\|TestMeterStrayConnection\|TestMeterFanGuard\|TestMeterRecoveryKnownMisses)$' ./e2e/` | ok, 271 s; `TestMeterRecovery` SKIP (opt-in) | PASS |
| Offline firmware rebuild | `make analyze-firmware-offline-check ANALYZE_SECRETS=example` | exit 0 | PASS |
| `internal/cli` | `go test -count=1 ./internal/cli/` | first run in parallel with three other heavy jobs: 3 failures (`TestFanAnalyzeRunBoardFailures/device_restarts`, `/interrupted`, `TestFanAnalyzeRunGaps/3_percent_loss`); alone: those two tests pass; full package alone: one run FAIL (`TestFanAnalyzeRunAbort/interrupted`, SIGINT landed at segment 13, test allows 9..12), the next run ok; 8 repetitions of `TestFanAnalyzeRun*` alone failed once (the same `interrupted` subtest) | PASS with WARNING: load-sensitive timing tests (untracked in deferred-items.md, which lists only `TestFanAnalyzeRunDeadLink`); none of them is changed by the gap plans except the `a hole after a duty step` subtest (07-14), which passed every time |
| Host leg of ANLZ-07 | `make e2e-meter-recovery` | not run (25 min opt-in, per instruction) | NOT RE-RUN |
| Pre-commit gate recorded by 07-18 | `GOFLAGS=-p=1 make check` (not re-run here, about 14 min) | 07-18 records exit 0 on `d171a52`, log not committed. Since `d171a52` only `analyze/README.md` and `.planning/` changed (checked: `git diff d171a52 -- . ':!.planning'` lists that one file). That tree contains 07-16's commits A (`a19635d`) and B (`a0e2a18`), so the earlier unverified gate runs of 07-16 are covered by it. The exit status is a recorded claim I did not reproduce; the packages it covers pass here individually | ACCEPTED, not independently reproduced |

## Probe Execution

No probe scripts declared by Phase 7 plans and none exist under `scripts/*/tests/`. SKIPPED.

## Requirements Coverage

All seven IDs appear in PLAN frontmatter (07-14..07-18 add MEAS-06 and ANLZ-07) and in REQUIREMENTS.md; no orphans.

| Requirement | Source plans | Status | Evidence |
|-------------|--------------|--------|----------|
| MEAS-01 | 07-04, 07-06, 07-07, 07-08 | SATISFIED (boot sub-row: override) | SC1 |
| MEAS-02 | 07-01, 07-04, 07-07, 07-09, 07-13 | SATISFIED; boot clause by code path, unit tests and guards only | override |
| MEAS-03 | 07-01, 07-03..07-06, 07-08, 07-13 | SATISFIED | SC4 |
| MEAS-04 | 07-04, 07-12, 07-13 | SATISFIED | offline check re-run here |
| MEAS-05 | 07-02, 07-05, 07-10, 07-12 | SATISFIED | e2e contract re-run here |
| MEAS-06 | 07-03, 07-05, 07-08, 07-09, 07-12, 07-14 | SATISFIED | SC5 |
| ANLZ-07 | 07-03, 07-10..07-12, 07-16, 07-18 | SATISFIED as decided (override), one named known item | SC6; the tick is correct only with the note beside it |

Bookkeeping defect, WARNING: REQUIREMENTS.md is internally inconsistent. The checkboxes of MEAS-01..MEAS-05 are still `[ ]` and the traceability table still says "Gaps Found" for MEAS-01, MEAS-03, MEAS-04, MEAS-05 (and `[ ]` against "Complete" for MEAS-02), left over from the 2026-11-15 `gaps_found` result. On the evidence above all five are satisfied (MEAS-02 with the boot override). They should be ticked when the phase closes.

## Prohibitions (must_haves.prohibitions)

Carried from 2026-11-15, plus the gap plans' own. All are judgment-tier and arrive `unverified, flagged`; my verdicts are **non-authoritative LLM-judge verdicts** with the flag `unverified-prohibition, human review recommended`.

| ID | Prohibition (short) | Verdict (non-authoritative) | Basis |
|----|---------------------|-----------------------------|-------|
| P-01..P-04, P-06..P-08 | as in 2026-11-15 | hold | unchanged files; no firmware, client or fixture change in 07-14..07-18 |
| P-05 | no key, address, SSID, PSK, MAC in output | partially violated on edge paths, unchanged | `--device localhost:1` resolved-address leak and review WR-01 of the first review are not touched by the gap plans; still WARNING |
| P-09 | do not tune FlatDelta, a band, tolerance, seed or plan to pass | holds | `git diff 3605811..HEAD` shows no change to `bands.go`, `tolerance.go`, `plan.go`, `fit/identify.go`; the host-leg result changed only by fixing the truth side |
| P-10 | a synthetic result must not gate or tune anything applied to real data | holds | host leg is opt-in and outside `make check`; the real-recording tests are separate |
| 07-16 P-14 | do not add a known miss the run did not log | holds | the list lost exactly the three CLEARED entries in 07-16; `stop.duty` was added only after the maintainer's `Carry` (07-18) |
| 07-16 P-17 | measure the leg once, do not repeat until green | holds | one run, no repeat recorded |
| 07-18 | do not alter bands, fit, replay, compare or `internal/` in the close-out | holds | `git diff eaac3db -- internal/` empty; code commit `d171a52` touched `e2e/` only |

## Anti-Patterns Found

No `TBD`, `FIXME`, `XXX` in the files changed by the gap plans (grep checked on `compare/metrics.go`, `measure/gaps.go`, `e2e/meter_test.go`, `meter_recovery_test.go`, `meter_recovery_diag_test.go`). Incremental review `07-REVIEW.md` (53ad189): 0 critical, 2 warnings, 4 info. I confirmed both warnings in code (above, items 4 and 5). Neither makes a must-have false, but both weaken the regression value of the carried exception.

| Finding | Severity | Status |
|---------|----------|--------|
| WR-01 twin test can never fail, skip text stale | Warning | confirmed |
| WR-02 known miss matched by path only | Warning | confirmed |
| IN-01..IN-04 | Info | read, not individually reproduced |
| First review WR-01..WR-05, IN-01..IN-05 (2026-11-15) | Warning / Info | still `open` in 07-REVIEW-DISPOSITION.md as of this phase; P-05 and WR-05 (PCNT count as `int`, about a year to wrap) unchanged |

## Human Verification Required

None open. The S4a boot measurement is the maintainer's permanent deferral (override), and the `Carry` decision on `stop.duty` is recorded.

## Gaps Summary

One gap, and it is small.

1. **SC2 "scheduled": Phase 7.1 is not in ROADMAP.md.** Everything code-shaped from the first real recording that was marked fix-now is done (F-01, F-02 rule, F-06, F-07). The model iteration (F-04/F-05), the F-01 replay-entry half, the F-02 residual and now the carried `stop.duty` exception all point at a phase that exists only in STATE.md and `deferred-items.md`. The previous verification asked for the roadmap insertion and for an F-01 gap plan; the plan was written and executed, the insertion was not done. Route: `/gsd-phase --insert 7.1` (not `/gsd-plan-phase --gaps`; no code change is needed to close this gap). Once the entry exists, SC2 is met and this phase is `passed` with two overrides.

**If the maintainer considers STATE.md Pending Todos to be "scheduled"**, accept it with an override instead:

```yaml
overrides:
  - must_have: "SC2: the changes that follow from the first real recording are made or scheduled before the hardening work builds on them"
    reason: "F-04/F-05, the F-01 replay-entry half and the F-02 residual are scheduled as decimal Phase 7.1 in STATE.md Pending Todos and deferred-items.md; the maintainer accepts that routing without a ROADMAP.md entry"
    accepted_by: "{name}"
    accepted_at: "{ISO timestamp}"
```

Not gaps, but for the next planning round: the carried `stop.duty` entry has no mechanism that forces its removal besides the `CLEARED` log line of a 25-minute opt-in run; consider fixing WR-01 and WR-02 and the per-path provenance assertion (parked 07-17's `fit.ProvenanceRows`) inside Phase 7.1. Update REQUIREMENTS.md MEAS-01..05 on phase close. Load-sensitive timing tests in `internal/cli` (`TestFanAnalyzeRunAbort/interrupted`, `TestFanAnalyzeRunBoardFailures`, `TestFanAnalyzeRunGaps/3_percent_loss`) should join the deferred flake list.

---

_Verified: 2026-12-05T23:55:00Z_
_Verifier: Claude (gsd-verifier)_
