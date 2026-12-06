---
phase: 07-measuring-firmware-and-board-link
verified: 2026-12-06T12:00:00Z
status: passed
score: 6/6 must-haves verified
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
    reason: "Measured once after the harness fix (07-16, 2026-11-16): 31 of 32 rows within band, the three earlier misses cleared, stop.duty value 0.05 equal to the truth but provenance unobservable (gap 15.5 noise variances against FlatDelta 20). The maintainer replied 'Carry' on 2026-12-05 (07-FINDINGS.md 'Decision (07-16): carry'; no 'ANLZ-07 tick (07-16): no' line). 07-18 carried stop.duty as a named known item in knownRecoveryMisses, owner Phase 7.1, and ticked ANLZ-07. Transcribed by the verifier from that recorded decision; it is the maintainer's acceptance, not the verifier's. Owner Phase 7.1 now exists in ROADMAP.md (commit fd6148f)."
    accepted_by: "maintainer (recorded decision 'Carry' of 2026-12-05, 07-16 checkpoint, transcribed by the verifier)"
    accepted_at: "2026-12-05T00:00:00Z"
re_verification:
  previous_status: gaps_found
  previous_score: 5/6
  gaps_closed:
    - "SC2 'scheduled': decimal Phase 07.1 'Model iteration and host-leg follow-ups (INSERTED)' now has its own section in ROADMAP.md (commit fd6148f, `roadmap.get-phase 07.1` finds it), depends on Phase 7, and its goal names the F-01 replay-entry half, the carried stop.duty known miss, and the host truth-verify failures plus review warnings WR-01/WR-02"
  gaps_remaining: []
  regressions: []
deferred:
  - truth: "F-03: the shipped profile fans/arctic-p12-pwm-pst.toml is the plain P12, not the bench fan (P12 Pro PST LN, ACFAN00343A/350A); the real fit must not be promoted"
    addressed_in: "Phase 8"
    evidence: "Phase 8 SC2: 'fans/arctic-p12-pwm-pst.toml is replaced by the measured schema 2 file through a reviewed change'; Phase 8 gate (1): 'with the fan SKU recorded'"
  - truth: "F-09: rms_windowed and duty rms limits are not reachable on a real fan; tolerance must be set from real repeatability"
    addressed_in: "Phase 8"
    evidence: "Phase 8 SC1: 'the tolerance (floor and k) is set from that real repeatability, not carried over from the provisional synthetic DefaultTolerance, and recorded before the held-out recording is taken'"
advisory:
  - finding: "Phase 07.1 goal text does not name F-04/F-05 (the model iteration its title promises) or the unanswered F-02 residual question (real start.duty / stop.duty still unobservable). They are owned by 7.1 only in STATE.md Pending Todos and deferred-items.md. Requirements are 'TBD', plans 0"
    category: other
    reason: "Not a Phase 7 gap: SC2 asks for a model iteration 'as a decimal phase', and that phase exists in the roadmap. Fold F-04/F-05 and the F-02 residual into the goal or success criteria when 07.1 is planned (/gsd-plan-phase 07.1), so the roadmap contract carries them"
    evidence_status: "none needed (documentation)"
  - finding: "STATE.md Pending Todos (the 'Decimal phase 7.1' line, 'Not created yet') and deferred-items.md line 12 ('to be inserted with /gsd-phase, not yet created') are stale after fd6148f"
    category: other
    reason: "Bookkeeping only; update at phase close"
    evidence_status: "none needed (documentation)"
  - finding: "REQUIREMENTS.md: checkboxes of MEAS-01..MEAS-05 are still [ ] and the traceability table still shows 'Gaps Found' from the 2026-11-15 result; all five are satisfied on the evidence (MEAS-02 with the S4a boot override). Tick at phase close"
    category: other
    reason: "left over from the earlier gaps_found result"
    evidence_status: "none needed (documentation)"
  - finding: "internal/cli load-sensitive timing tests (TestFanAnalyzeRunAbort/interrupted, TestFanAnalyzeRunBoardFailures/{device_restarts,interrupted}, TestFanAnalyzeRunGaps/3_percent_loss) fail intermittently under host load and are not in deferred-items.md (which lists only TestFanAnalyzeRunDeadLink)"
    category: other
    reason: "observed 2026-12-05; pass alone, flaky under load; add to the deferred flake list"
    evidence_status: "observed, not reproduced here (no code change since)"
  - finding: "Open review warnings from 07-REVIEW.md, now owned by Phase 07.1: WR-01 (TestRecoveryBandsHostConditions can never fail, hostLegOpen is a non-empty constant, skip text stale), WR-02 (classifyRecovery matches the known stop.duty item by path only; a worse failure within 0.01 is reported as the known item). First-review WR-01..WR-05 and P-05 (resolved-address leak on `--device localhost:1`) remain open in 07-REVIEW-DISPOSITION.md"
    category: other
    reason: "confirmed in code on 2026-12-05; none makes a must-have false; they weaken the regression value of the carried exception"
    evidence_status: "code read"
coincidental_reliance_items:
  - truth: "SC6: the host leg recovers the synthetic Arctic within the Phase 6 bands"
    reason: fixture-only
    harden: "The leg fits with Base = the truth fan, so an unobservable value is written as the truth's own number and passes the band silently. Only stop.duty is checked for provenance 'measured' (fit/bands.go). That the other eight judged paths are measured rests on one offline refit of the 07-16 recording, not on an assertion. Assert KindMeasured per judged path (fit.ProvenanceRows of the parked 07-17) or fit with a base that differs from the truth. Owner: Phase 07.1."
---

# Phase 7: Measuring Firmware and Board Link Verification Report

**Phase Goal:** A real fan on a real Rev 4.0 (ESP32-C6) board is recorded as early as possible, and what the recording shows shapes the rest. Hardware spikes settle the instrument design, one real Arctic P12 recording goes through the Phase 6 chain, and then the measuring firmware (fail-safe at 100 %), the Go native API client and `sil fan-analyze run` are hardened so a board can be measured safely and repeatably.
**Verified:** 2026-12-06T12:00:00Z
**Status:** passed (with two maintainer-recorded overrides, SC3 boot clause and SC6 `stop.duty`; no human verification items)
**Re-verification:** Yes, second re-verification, after commit fd6148f inserted Phase 07.1 into ROADMAP.md. Previous: `gaps_found`, 5/6 (e086f51), whose only gap was SC2 "scheduled".

## Verdict in one paragraph

The previous report found the code goal met and a single bookkeeping gap: the owner of the carried exceptions, decimal Phase 7.1, existed only as a todo. Commit fd6148f is docs-only (`git diff --stat e086f51 HEAD`: `.planning/ROADMAP.md`, `.planning/STATE.md`, `.planning/phases/07.1-.../.gitkeep`; no code file) and adds `### Phase 07.1: Model iteration and host-leg follow-ups (INSERTED)` to ROADMAP.md. `gsd-tools roadmap.get-phase 07.1` now finds it. SC2's "made or scheduled" is therefore true on its own, so the alternative SC2 override stanza proposed last time is not needed and is dropped. The five passed items were re-checked by reference (nothing changed) plus cheap commands. Phase 7 is `passed` with the same two overrides as before. The advisories below carry over to Phase 07.1 and phase close.

## Goal Achievement

### Observable Truths (ROADMAP success criteria; PLAN must_haves added no weaker scope)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | Spike results from a real Rev 4.0 board are recorded and the firmware design follows | VERIFIED (regression) | No file under `.planning/phases/07-.../07-SPIKES.md`, `analyze/firmware/` or `components/` changed since e086f51 (diff is three planning files only); evidence of 2026-12-05 stands |
| 2 | One real Arctic recording through `fit`, `verify`, `report`; what it shows is written down; the resulting changes are made or scheduled before hardening builds on them | VERIFIED (was PARTIAL) | Made: F-07 (07-09), F-02 rule (07-11), F-01 `startDuty` tail rule and `EntryDuty` gap rule (07-14), F-06 skipped line (07-14); recordings and `07-FINDINGS.md` unchanged. Scheduled: ROADMAP.md lines 246-254 hold Phase 07.1 (INSERTED), `Depends on: Phase 7`, goal items (1) F-01 second half from the parked 07-17-PLAN.md, (2) carried `stop.duty` known miss to be removed from `knownRecoveryMisses`, (3) host truth-verify failures (`start_duty` 0.08, `rms_windowed` 93.49) and WR-01/WR-02. The 07-08 plan line (219) now says "inserted 2026-12-06 as Phase 07.1"; the phase directory `.planning/phases/07.1-model-iteration-and-host-leg-follow-ups/` exists; STATE.md has the roadmap-evolution entry. Residual, see advisory: the goal text does not name F-04/F-05 or the F-02 residual question |
| 3 | `make analyze-firmware` builds through the pinned image, offline rebuild works; on the board all fans go to 100 % on boot and on disconnect, no flash writes | VERIFIED (override: boot on hardware) | Evidence of 2026-12-05 stands by reference (offline check exit 0, `make test-cpp` 66 / 140 / 33, host failsafe and stray-connection tests); no firmware or component file changed. Boot clause stays under the S4a override |
| 4 | On-device sequences, device-timestamped sequence-numbered counts at the established rate, one stock `pulse_counter` cross-check | VERIFIED (regression) | Unchanged code and fixtures; vectors and real recordings as before |
| 5 | Go client (Noise only, pings, entities by name) passes a contract test against the host firmware; `run` preflights, runs, writes a recording; abort leaves 100 % | VERIFIED (regression) | Unchanged code; `go vet ./...` clean here; e2e guard tests pass here (below) |
| 6 | Synthetic fans measured against the sim, on the fake board and through the host firmware over the native API, fit back to their known parameters (regression test) | PASSED (override) for the host-leg `stop.duty` provenance; VERIFIED for everything else | Fake-board legs unchanged; host leg is the one 07-16 run (31 of 32 rows within the unchanged bands), not re-run (25-minute opt-in, per instruction). `knownRecoveryMisses` holds exactly one entry, `stop.duty`, pinned by `TestMeterRecoveryKnownMisses` (passes here) |

**Score:** 6/6 truths verified (SC3 via the S4a override, SC6 via the maintainer's `Carry`); 0 present-but-behavior-unverified.

### Why SC2 now passes (re-check in full)

SC2 as written: "The changes that follow (a `rec_schema` bump, plan timings, a model iteration as a decimal phase if needed) are made or scheduled before the hardening work builds on them."

- Made: every fix-now disposition of the maintainer's 2026-11-15 acceptance has landed in code (F-01 tail rule and gap rule, F-02 profile rule, F-06 skip line, F-07 preflight settle), unchanged since the last report.
- Scheduled: the one item that is a decimal phase by SC2's own wording, the model iteration, is now a roadmap phase (07.1, inserted after Phase 7, before Phase 8, `Depends on: Phase 7`). The exception that previously had no roadmap owner (carried `stop.duty`, ANLZ-07 override) now has one, and its removal is in the goal text. Phase 8 deliverables are untouched and F-03/F-09 stay deferred to Phase 8 with roadmap evidence.
- Not required for SC2, and recorded as advisory: Phase 07.1 has `Requirements: TBD`, `Plans: 0`, and its goal text does not list F-04/F-05 or the F-02 residual. A planner reading only the roadmap would miss those two; STATE.md and `deferred-items.md` carry them. This is plan-time work for `/gsd-plan-phase 07.1`, not a Phase 7 gap.

### SC6 / ANLZ-07, as decided (unchanged)

See the 2026-12-05 judgement: eight of nine judged paths and all curve points recovered inside the unchanged bands on the host leg; `stop.duty` is not recovered (the fit declines to claim it), the maintainer saw the row and chose `carry`. The override stays. What remains open and is now owned by Phase 07.1: the cause of the `stop.duty` miss is not isolated (the fit change that would test it, 07-17, was never run); the host leg ran once, on `a19635d`, not on the final tree; the known item is matched by path only (WR-02); the offline twin cannot fail (WR-01); per-path provenance of the other eight paths is not asserted (coincidental reliance, above); the verify side of the same cause shows on the true Arctic's host recording (`start_duty` 0.08, `rms_windowed` 93.49).

### S4a / boot clause (override, unchanged)

No hardware measurement of "100 % on boot" exists; the maintainer permanently deferred it (07-07). Code path, `empty_core_holds_100`, `boot_fs_event` and the firmware-config guards are the evidence. The milestone audit must list this clause as not measured on hardware.

## Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `.planning/ROADMAP.md` Phase 07.1 section | owner of the carried follow-ups | VERIFIED | present, queried successfully; the one change since the last report |
| `analyze/firmware/**`, `components/sim_bus/**` | measuring firmware, offline build | VERIFIED | untouched since e086f51 |
| `internal/apiclient/**`, `internal/analyze/**`, `internal/cli/analyze_run.go` | client, session, preflight, gap rule, run | VERIFIED | untouched since e086f51; `go vet ./...` clean |
| `e2e/meter_test.go` `meterUp`, `TestMeterFanGuard`; `e2e/meter_recovery_test.go` `knownRecoveryMisses` | truth-fan guard, one named known item | VERIFIED | `TestMeterFanGuard` and `TestMeterRecoveryKnownMisses` pass here |
| `testdata/real/*.ndjson`, `07-FINDINGS.md`, `07-SPIKES.md`, `deferred-items.md` | records | VERIFIED | unchanged |

## Key Link Verification

| From | To | Via | Status | Details |
|------|----|----|--------|---------|
| `knownRecoveryMisses.stop.duty` | Phase 07.1 | comment, STATE.md, ROADMAP.md goal item (2) | WIRED | was NOT_WIRED to the roadmap; fixed by fd6148f |
| `meterUp` | embedded schema 2 Arctic | `SIL_FAN_DIR=` + `meterFanMismatch` | WIRED | guard test passes here |
| `measure.EntryDuty` | `CheckGaps` segment 0 | `prevDuty := EntryDuty` | WIRED | fit's replay does not read it yet; goal item (1) of 07.1 |
| Parked `07-17-PLAN.md` | Phase 07.1 | named as the starting point in ROADMAP.md goal and wave-4 text | WIRED | |

## Data-Flow Trace (Level 4)

Unchanged from 2026-12-05 (no code change). `cross_check` on a hardware full plan remains unshown (STATIC on the short bench plan), not a blocker.

## Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Vet, format | `go vet ./...`, `gofmt -l .` | clean, no output | PASS |
| Host guard and known-miss list | `go test -tags sil_e2e ./e2e -run 'TestMeterFanGuard\|TestKnownRecoveryMisses\|TestMeterRecoveryKnownMisses' -count=1` | `ok` (4.4 s); the opt-in `TestMeterRecovery` is not selected | PASS |
| Code unchanged since last report | `git diff --stat e086f51 HEAD` | `.planning/ROADMAP.md`, `.planning/STATE.md`, `.gitkeep` only | PASS |
| Phase 07.1 resolvable | `gsd-tools query roadmap.get-phase 07.1` | found, goal and section returned | PASS |
| Fingerprint | `gsd-tools query verification.fingerprint` over the 97 covered files | digest equal to the previous report (docs-only change touches no covered file) | PASS |
| Host leg of ANLZ-07 | `make e2e-meter-recovery` | not run (20-25 min opt-in, per instruction) | NOT RE-RUN |
| `make check` | not run (about 14 min, per instruction); the 2026-12-05 report accepted 07-18's recorded exit 0 on `d171a52`, and nothing but planning files changed since | ACCEPTED, not independently reproduced |

## Probe Execution

No probe scripts declared by Phase 7 plans and none exist under `scripts/*/tests/`. SKIPPED.

## Requirements Coverage

All seven IDs appear in PLAN frontmatter and in REQUIREMENTS.md; no orphans.

| Requirement | Status | Evidence |
|-------------|--------|----------|
| MEAS-01 | SATISFIED (boot sub-row: override) | SC1 |
| MEAS-02 | SATISFIED; boot clause by code path, unit tests and guards only | override |
| MEAS-03 | SATISFIED | SC4 |
| MEAS-04 | SATISFIED | SC3 |
| MEAS-05 | SATISFIED | SC5 |
| MEAS-06 | SATISFIED (already ticked) | SC5 |
| ANLZ-07 | SATISFIED as decided (override), one named known item owned by 07.1 | SC6 |

WARNING (bookkeeping, advisory): REQUIREMENTS.md still shows MEAS-01..MEAS-05 unticked with "Gaps Found" rows. Tick them at phase close.

## Prohibitions (must_haves.prohibitions)

All judgment-tier, flagged `unverified-prohibition, human review recommended`; verdicts are non-authoritative LLM-judge verdicts. No code changed since the previous report, so the 2026-12-05 table stands: P-01..P-04, P-06..P-10 and the 07-16/07-18 prohibitions hold; P-05 (no resolved address in output) is partially violated on the edge path `--device localhost:1`, unchanged, WARNING.

## Anti-Patterns Found

No change since the previous report. No `TBD`/`FIXME`/`XXX` in the code files changed by the gap plans. Review `07-REVIEW.md`: 0 critical, 2 warnings (WR-01, WR-02, both confirmed, now owned by 07.1), 4 info. First-review WR-01..WR-05 and IN-01..IN-05 remain open in `07-REVIEW-DISPOSITION.md`. (`TBD` in the ROADMAP's 07.1 requirements and plans lines is planning text, not a code marker.)

## Human Verification Required

None. The S4a boot measurement is the maintainer's permanent deferral (override); the `Carry` decision on `stop.duty` is recorded.

## Gaps Summary

None. The single gap of the previous report (SC2 "scheduled", Phase 7.1 not in ROADMAP.md) is closed by fd6148f. The advisories in the frontmatter are for Phase 07.1 planning and phase close: put F-04/F-05 and the F-02 residual into the 07.1 goal or success criteria, assign requirements, refresh the two stale "not yet created" lines in STATE.md and `deferred-items.md`, tick MEAS-01..05, add the `internal/cli` load-sensitive tests to the deferred flake list, and take WR-01/WR-02 and the per-path `KindMeasured` assertion (parked 07-17's `fit.ProvenanceRows`) into 07.1.

---

_Verified: 2026-12-06T12:00:00Z_
_Verifier: Claude (gsd-verifier)_
