---
phase: "07"
slug: "measuring-firmware-and-board-link"
status: verified
# threats_open = count of OPEN threats at or above workflow.security_block_on severity (the blocking gate)
threats_open: 0
asvs_level: 1
created: "2026-12-06"
---

# Phase 07 — Security

> Per-phase security contract: threat register, accepted risks, and audit trail.
> Register built from the `<threat_model>` blocks of 07-01..07-18-PLAN.md (authored at plan time) and the SUMMARY `## Threat Flags`; verified by gsd-security-auditor at HEAD 8bda8c8 (ASVS L1, block_on high).

---

## Trust Boundaries

| Boundary | Description | Data Crossing |
|----------|-------------|---------------|
| host command → device core | text written to the 'Meter Command' entity reaches a parser on the board | from 07-01-PLAN.md |
| device line → host parser | text sensor states from the board (or a hostile device on the LAN) reach the Go parser | from 07-01-PLAN.md |
| bench LAN → client | the board (or anything answering on the address) sends frames the client decrypts and decodes | from 07-02-PLAN.md |
| caller → client | the key is handed in by the CLI | from 07-02-PLAN.md |
| board report → recording | the duty a board says it applied becomes the cmd duty that verify and fit read | from 07-03-PLAN.md |
| maintainer secrets → build | Wi-Fi credentials, Noise key and OTA password enter the firmware image | from 07-04-PLAN.md |
| internet → toolchain cache | the one-time ESP-IDF fetch (accepted locality exception) | from 07-04-PLAN.md |
| bench LAN → board | the native API (Noise) and OTA listen on the IoT network | from 07-04-PLAN.md |
| user → CLI | address, key, plan path and output path | from 07-05-PLAN.md |
| board (bench LAN) → Meter | text sensor and sensor states parsed into records | from 07-05-PLAN.md |
| CLI → filesystem | the recording at --out | from 07-05-PLAN.md |
| bench env file → tests | the board address and key enter the test process from a file outside the repo | from 07-06-PLAN.md |
| tests → committed docs | spike results are written into the public repo | from 07-06-PLAN.md |
| board logs → committed doc | DEBUG lines may carry network details | from 07-07-PLAN.md |
| bench → public repo | real recordings and findings are committed to a public repository | from 07-08-PLAN.md |
| host process → board | the run commands duties; its exit paths decide the fan state the board is left in | from 07-09-PLAN.md |
| board data → recording | device records decide whether a file is a measurement | from 07-09-PLAN.md |
| test host network → host firmware API | the host firmware's native API listens on all interfaces during e2e runs | from 07-10-PLAN.md |
| sim-bus → sim_bus count sensor | the engine pushes rates that become counts | from 07-10-PLAN.md |
| recording → fitted fan file | what fit writes as measured becomes the library candidate after review | from 07-11-PLAN.md |
| synthetic results → decisions about real fans | regression evidence must not stand in for real-data acceptance | from 07-12-PLAN.md |
| docs → public repo | bench instructions are published | from 07-12-PLAN.md |
| repository YAML → flashed board | configuration drift reaches a board that is measured unattended between physical steps | from 07-13-PLAN.md |
| sibling repository → test | the hardware package is read with git show from ../wifi-fancontroller | from 07-13-PLAN.md |
| build script → terminal and logs | the dry-run and build output is printed | from 07-13-PLAN.md |
| recording → verdict | the verdict decides whether a fitted fan is accepted; a looser rule there hides misfits | from 07-14-PLAN.md |
| run recording → gap rule | the gap rule decides whether a recording is a measurement at all | from 07-14-PLAN.md |
| diagnosis → fix selection | the Side and Branch lines decide what 07-16 changes; a wrong line sends a fix to the wrong layer | from 07-15-PLAN.md |
| diagnostic artifacts → repository | kept recordings and logs live in scratch, outside the repo | from 07-15-PLAN.md |
| e2e harness → host instance | the harness decides which fan library the instance runs; the wrong library makes the leg measure a different fan than the test judges against (the 07-12 to 07-15 loop) | from 07-16-PLAN.md |
| synthetic regression → acceptance claims | a better-looking host leg must mean the fit recovers the fan through the measuring path, not that a list was emptied, a row left out or a stand-in copied the truth | from 07-16-PLAN.md |
| changed fit → committed real recordings | the C fix changes what the real fixtures fit to; a re-pin could hide a regression on real data | from 07-17-PLAN.md |
| maintainer decision → repository state | the close-out must do what the recorded decision says, not more (a tick beyond the measurement) and not less | from 07-18-PLAN.md |

---

## Threat Register

| Threat ID | Plan | Category | Component | Severity | Disposition | Mitigation | Status |
|-----------|------|----------|-----------|----------|-------------|------------|--------|
| T-07-01 | 07-01 | Tampering / Denial of service | meter_core.h MeterCore::command | medium | mitigate | 64-byte cap checked before parsing, fixed buffers, strict field count and ranges, every refusal is an err event that changes no duty (Task 2 refusal checks) | closed |
| T-07-02 | 07-01 | Denial of service | internal/analyze/meterline Parse* | medium | mitigate | length cap per line kind before any split, at most 10 records, integer-only fields, refuse not skip (Task 3 bad rows) | closed |
| T-07-03 | 07-01 | Tampering (safety) | meter_core.h failsafe/switch_due | high | mitigate | fail-safe takes the lock, cancels the switch and clears the FIFO before writing 100 %; a late switch on an idle core writes nothing (adjacency check abort_wins_over_due_… | closed |
| T-07-SC | 07-01 | Tampering | Go module / package installs | high | mitigate | no new dependency (RESEARCH Package Legitimacy Audit: none); `git diff --exit-code go.mod go.sum` in Task 3 | closed |
| T-07-04 | 07-02 | Spoofing | transport.go handshake | high | mitigate | Noise_NNpsk0 with the board key only; plaintext indicator → plaintext_api, rejected or incomplete handshake → handshake_rejected; no fallback (TestConnRefuses) | closed |
| T-07-05 | 07-02 | Information disclosure | conn.go / transport.go errors | high | mitigate | errors are *ProbeError built from fixed text and scrubbed net errors, never the key; a test scans every produced error for the key and its base64 | closed |
| T-07-06 | 07-02 | Denial of service | conn.go reader | medium | mitigate | message cap 32768, string cap 4096, bounded states buffer that closes the connection when full instead of growing (TestConnRefuses) | closed |
| T-07-07 | 07-02 | Tampering | apiproto decoders | medium | mitigate | strict wire-type handling, truncated fields refused, unknown fields skipped by wire type only; golden bytes pin field numbers | closed |
| T-07-SC | 07-02 | Tampering | Go module installs | high | mitigate | no new module: flynn/noise already in go.mod; `git diff --exit-code go.mod go.sum` in Task 3 | closed |
| T-07-08 | 07-03 | Tampering (integrity of the verdict) | recording.Spans / compare metrics | medium | mitigate | roles, names and the from-rest test come from the plan duty; the reader still bounds the cmd duty within 0.005 of the plan (cmdDutyTol); TestQuantisedCmdDuty fails on a… | closed |
| T-07-SC | 07-03 | Tampering | Go module installs | high | mitigate | no new dependency; Task 3 runs `git diff --exit-code go.mod go.sum` | closed |
| T-07-09 | 07-04 | Information disclosure | analyze/firmware/secrets.yaml, build.sh output | high | mitigate | secrets.yaml covered by the existing .gitignore rule; secrets.example.yaml holds placeholders only; build.sh never prints secrets or the docker env; staging lives in the… | closed |
| T-07-10 | 07-04 | Spoofing / Elevation of privilege | native API and OTA on the board | high | mitigate | `api: encryption` with a per-board key from secrets.yaml (Task 2; TestFirmwareConfig in 07-13 fails without it), no plaintext API, OTA protected by ota_password; no capt… | closed |
| T-07-11 | 07-04 | Tampering | toolchain fetch and image | medium | mitigate | image string identical to fwbuild.Image (tag and digest) with --pull=never, checked in the Task 2 dry-run output and pinned by TestBuildScript (07-13); the fetch is ESPH… | closed |
| T-07-12 | 07-04 | Tampering (safety) | fail-safe wiring | high | mitigate | the one boot trigger (FanMeter::setup at HARDWARE - 1, core.boot() before the PCNT allocation, no boot automation in the YAML) and the disconnect trigger with its state_… | closed |
| T-07-13 | 07-04 | Tampering (integrity of the measurement) | pin table, stock cross-check layout | medium | mitigate | maintainer checkpoint (Task 1), spike S0 on the board (07-06, route R-S0-PINS on failure); committed golden with stock_ports and TestPinDrift against the hardware packag… | closed |
| T-07-SC | 07-04 | Tampering | package installs | high | mitigate | no Go, Python or ESP registry dependency added (no json:, no cg.add_library); `git diff --exit-code go.mod go.sum` | closed |
| T-07-14 | 07-05 | Information disclosure | analyze_run.go, meter.go, recording header | high | mitigate | key from file or env (argv only with a warning), never echoed; redactAddr on every MeterError; header board is the fixed --board-id, never the device name; tests assert… | closed |
| T-07-15 | 07-05 | Denial of service | meter.go Next, native.go buffer | medium | mitigate | meterline caps per line, the apiclient message caps, the stale timeout on the injected clock, the plan's own segment and sample caps (recording.ValidatePlan) bound the b… | closed |
| T-07-16 | 07-05 | Spoofing | DialMeter | medium | mitigate | Noise with the board key, Need of the four meter entities and at least one stock sensor by name, info proto 1; anything else is board_firmware_mismatch; records whose ap… | closed |
| T-07-17 | 07-05 | Tampering | --out, recording content | medium | mitigate | checkOutNotInput with IsPlanFile; writeFileAtomic only after a complete run; holes kept, never filled (TestNativeBoardGapsKept) | closed |
| T-07-SC | 07-05 | Tampering | Go module installs | high | mitigate | no new dependency; `git diff --exit-code go.mod go.sum` in Task 3 | closed |
| T-07-18 | 07-06 | Information disclosure | 07-SPIKES.md, bench results | high | mitigate | tests log "<device>" and never the key; results go to a scratch SIL_BENCH_OUT outside the repo; a grep against the bench.env values gates the commit (Task 3 acceptance) | closed |
| T-07-19 | 07-06 | Availability (fail-safe) | S1/S2 load clients | medium | mitigate | the extra subscribed clients are closed by t.Cleanup before the test returns; benchMeter's Close sends X first, so the board ends at 100 % | closed |
| T-07-SC | 07-06 | Tampering | package installs | high | mitigate | no dependency added; the bench uses only the repo's Go code and the system ping | closed |
| T-07-20 | 07-07 | Denial of service (safety) | fail-safe on a silently dead link | medium | accept | D-18: the board cools nothing; the keepalive bound (60 s + 150 s) is measured by S4(d) and recorded for the maintainer; no extra trigger by decision (OQ2-WIFI in 07-04) | closed |
| T-07-21 | 07-07 | Information disclosure | 07-SPIKES.md audit lines | high | mitigate | only sync lines are recorded, never the full DEBUG stream; the commit is gated by a grep against the bench.env values and a MAC pattern | closed |
| T-07-22 | 07-07 | Denial of service | helper child processes | low | mitigate | every child is SIGKILLed and reaped in t.Cleanup; acceptance checks with pgrep | closed |
| T-07-SC | 07-07 | Tampering | package installs | high | mitigate | no dependency added | closed |
| T-07-23 | 07-08 | Information disclosure | testdata/real/*, 07-FINDINGS.md | high | mitigate | headers carry only fixed fields (07-05); TestRealFixturesScrubbed runs in every `make check` with pattern and env-value scans | closed |
| T-07-24 | 07-08 | Tampering / Repudiation | testdata/real fixtures | medium | mitigate | byte-identical copies with sha256 in README.md, checked by TestRealFixturesScrubbed; never edited (prohibition) | closed |
| T-07-SC | 07-08 | Tampering | package installs | high | mitigate | no dependency added; `git diff --exit-code go.mod go.sum` | closed |
| T-07-25 | 07-09 | Tampering (safety) | RunCmd cleanup, NativeBoard.Abort | high | mitigate | deferred X on a fresh context on every post-dial exit path, acknowledged by fs abort; the board's disconnect fail-safe as the second layer; TestFanAnalyzeRunAbort and Te… | closed |
| T-07-26 | 07-09 | Information disclosure | preflight/gap details, .invalid files | medium | mitigate | the 07-05 redaction applies to every new message; tests assert no address, MAC or key in stdout, stderr, detail and the .invalid file | closed |
| T-07-27 | 07-09 | Denial of service | stale or flooding board | medium | mitigate | the 07-05 stale timeout and caps abort the run as board_unreachable, which runs the same cleanup | closed |
| T-07-28 | 07-09 | Tampering (integrity of measurements) | --out | medium | mitigate | --out is written only for a complete recording that passes CheckGaps; everything else goes to .invalid; --base and plan files are guarded inputs | closed |
| T-07-SC | 07-09 | Tampering | package installs | high | mitigate | no dependency added; `git diff --exit-code go.mod go.sum` | closed |
| T-07-29 | 07-10 | Elevation of privilege | host firmware API during e2e | low | accept | Noise with the per-instance key (sil's identity scheme); the API binds to all interfaces as for every sil instance (STACK: CI runners must firewall it); the tests dial 1… | closed |
| T-07-30 | 07-10 | Spoofing / Denial of service | on_client_disconnected guard | medium | mitigate | TestMeterStrayConnection: an unauthenticated stray neither changes duty nor trips the fail-safe while the measuring client is connected | closed |
| T-07-SC | 07-10 | Tampering | package installs | high | mitigate | no Go, Python or C++ dependency added; `git diff --exit-code go.mod go.sum` | closed |
| T-07-31 | 07-11 | Repudiation / Tampering (integrity of p… | fit.go stop-duty rule | medium | mitigate | both candidates at their minima, deterministic scanFlat tests, the stopGap assertion and the mutation proof keep a flat stop duty from being written measured (Phase 6 D-… | closed |
| T-07-SC | 07-11 | Tampering | package installs | high | mitigate | no dependency added; `git diff --exit-code go.mod go.sum` | closed |
| T-07-32 | 07-12 | Tampering (integrity of acceptance) | fit/bands.go, host leg | medium | mitigate | bands moved unchanged and shared by both legs; a miss goes to the maintainer, never widened (prohibition); real tolerance stays Phase 8's | closed |
| T-07-33 | 07-12 | Information disclosure | analyze/README.md, README.md | medium | mitigate | placeholders only; acceptance checks for IPv4 addresses | closed |
| T-07-SC | 07-12 | Tampering | package installs | high | mitigate | no dependency added; `git diff --exit-code go.mod go.sum` in Task 3 | closed |
| T-07-34 | 07-13 | Tampering (safety) | meter-common.yaml / meter-c6.yaml fail-safe and no-flash-wr… | high | mitigate | TestFirmwareConfig in every `make check` with one mutation subtest per rule (Task 2); a failing rule stops the plan at a checkpoint and is never weakened | closed |
| T-07-35 | 07-13 | Tampering (locality) | build.sh network choice | medium | mitigate | `--network none` whenever the cache exists and `--offline-check` refusing without it, pinned by TestBuildScript; the real offline rebuild runs in Task 1 | closed |
| T-07-36 | 07-13 | Information disclosure | build.sh output | medium | mitigate | TestBuildScript no_secret_in_output runs on a temp copy without secrets.yaml and asserts no secrets value is printed | closed |
| T-07-37 | 07-13 | Tampering (integrity of the measurement) | pin table and stock layout | medium | mitigate | golden with the decision ids and the hardware package sha256, TestPinDrift against git show of the pinned refs, mutation subtests (Task 3) | closed |
| T-07-SC | 07-13 | Tampering | package installs | high | mitigate | no dependency added (go.yaml.in/yaml/v3 is already in go.mod); `git diff --exit-code go.mod go.sum` | closed |
| T-07-38 | 07-14 | Tampering (integrity of the verdict) | compare.startDuty | medium | mitigate | the tail rule keeps "running" for a fan still turning at the end of the span (subtest "still turning", the Noctua skip in TestDutyMetricsSkip), applies to both series al… | closed |
| T-07-39 | 07-14 | Tampering (integrity of the measurement) | measure.CheckGaps | medium | mitigate | the segment 0 change only adds violations (P-12); DefaultGapLimits unchanged; three new TestCheckGaps cases pin both sides of TransientStep and the 2 s window | closed |
| T-07-40 | 07-14 | Repudiation (integrity of the golden) | report.golden.html | low | mitigate | regenerated only when the sole diff is skipped-table rows for t90 steps; any other diff stops the plan; the diff summary goes into the SUMMARY | closed |
| T-07-SC | 07-14 | Tampering | package installs | high | mitigate | no dependency added; `git diff --exit-code go.mod go.sum` in Task 3 | closed |
| T-07-43 | 07-15 | Information disclosure | kept recordings, run logs | low | accept | synthetic data from a local `sil up` instance; kept in the scratch directory, never committed; the instance key file stays in t.TempDir (0600) as in 07-12 | closed |
| T-07-44 | 07-15 | Denial of service (test budget) | TestRecoveryBandsHostConditions in make check | low | mitigate | one fit in the passing path (about 20 s CPU under -race); the single-condition variants run only after a miss | closed |
| T-07-45 | 07-15 | Tampering (integrity of the diagnosis) | the Side and Branch lines in 07-FINDINGS.md, hostLegOpen | medium | mitigate | Side from the twin alone and Branch from the first matching row of the decision rule (rows 1 to 5, the last a catch-all to D), checked by the Task 2 pair check, which al… | closed |
| T-07-SC | 07-15 | Tampering | package installs | high | mitigate | no dependency added; go.mod and go.sum are in the Task 2 git diff gate against plan_head_before | closed |
| T-07-42 | 07-16 | Tampering (shared sim layer, fit, model) | components/sim_bus, analyze/firmware, internal/ | medium | mitigate | not touched: the allowlist line of Task 2 (only e2e/meter_test.go, e2e/meter_recovery_test.go, Makefile comment lines and .planning/ may differ from plan_head_before; in… | closed |
| T-07-49 | 07-16 | Tampering (integrity of acceptance) | knownRecoveryMisses, the Outcome line, the row table | high | mitigate | the list may only lose entries the run logged as CLEARED (subset and equality command, P-14) and classifyRecovery is byte-identical; the Outcome line is checked against… | closed |
| T-07-50 | 07-16 | Information disclosure | kept host recording, run logs, fit and verify JSON | low | accept | synthetic data from a local `sil up` instance on 127.0.0.1; kept under `$SCRATCH`, never committed; the env file under `.git/` holds only that path and a commit sha; 07-… | closed |
| T-07-51 | 07-16 | Spoofing (identity of the measured fan) | e2e harness, meterUp, `sil up` instance | high | mitigate | meterUp checks the instance's own `sil status` (`ports[0].fan`) and `sil fans -i` entry (`schema` 2, the whole entry equal to control.NewFanInfo of the truth file) and f… | closed |
| T-07-SC | 07-16 | Tampering | package installs | high | mitigate | no dependency added; go.mod and go.sum in the Task 1 gate and the Task 2 allowlist line | closed |
| T-07-41 | 07-17 | Tampering (integrity of acceptance) | bands.go, ProvenanceRows, the twin | high | mitigate | bands.go only gains lines (its diff against plan_head_before has no removed line, Task 1 acceptance); fit.ProvenanceRows turns an unobservable judged path into a miss in… | n/a — 07-17 parked for Phase 07.1, not executed |
| T-07-46 | 07-17 | Information disclosure | before/after JSON, fit files, twin and test logs | low | accept | fits of the already scrubbed real fixtures (TestRealFixturesScrubbed) and synthetic twin data; kept under `$SCRATCH`, never committed; the env file under `.git/` holds o… | n/a — 07-17 parked for Phase 07.1, not executed |
| T-07-47 | 07-17 | Tampering (integrity of real-recording… | stopprofile_test.go, analyze_real_test.go, the in-sample an… | high | mitigate | Task 1 commits nothing, so the fit change reaches a commit only through Task 2's gate, every part of it a command on `$SCRATCH/after`: G1a to G1d (keep-invariant values:… | n/a — 07-17 parked for Phase 07.1, not executed |
| T-07-48 | 07-17 | Denial of service (test budget) | internal/analyze/fit in make check | low | mitigate | the hold applies only to running-entry recordings (about 5 % more replay steps; from-rest legs bit-identical); the twin runs one fit on its passing path; `-timeout 20m`… | n/a — 07-17 parked for Phase 07.1, not executed |
| T-07-SC | 07-17 | Tampering | package installs | high | mitigate | no dependency added; go.mod and go.sum in the Task 1 acceptance and the Task 2 gate | n/a — 07-17 parked for Phase 07.1, not executed |
| T-07-52 | 07-18 | Tampering (integrity of acceptance) | knownRecoveryMisses, TestMeterRecovery, the ANLZ-07 tick an… | high | mitigate | every task and verify line switches on the one recorded decision line; close requires the green Outcome line, an empty list and no missed row in the 07-16 table (STATE c… | closed |
| T-07-53 | 07-18 | Information disclosure | on fit-change-now: kept host recording, run log, fit and ve… | low | accept | synthetic data from a local `sil up` instance on 127.0.0.1; kept under `$SCRATCH`, never committed; the records and the README carry numbers only, no address, key or MAC… | closed |
| T-07-SC | 07-18 | Tampering | package installs | high | mitigate | no dependency added; go.mod and go.sum in the Task 1 gate and protected-path lines | closed |

*Status: open · closed · open — below high threshold (non-blocking)*
*Severity: critical > high > medium > low — only open threats at or above workflow.security_block_on count toward threats_open*
*Disposition: mitigate (implementation required) · accept (documented risk) · transfer (third-party)*
*Per-threat evidence (file:line, test names) is in the 2026-12-06 auditor verdict; key anchors: meter_core.h MAX_COMMAND / failsafe, meterline caps, apiclient transport/conn redaction and caps, build.sh pinned image + `--network none`, TestFirmwareConfig mutations, TestRealFixturesScrubbed, TestMeterFanGuard, the carried `knownRecoveryMisses` = {stop.duty}.*

---

## Accepted Risks Log

| Risk ID | Threat Ref | Rationale | Accepted By | Date |
|---------|------------|-----------|-------------|------|
| AR-07-01 | T-07-20 | D-18: the board cools nothing; the keepalive bound (60 s + 150 s) is measured by S4(d) and recorded for the maintainer; no extra trigger by decision (OQ2-WIFI in 07-04) (rationale in 07-07-PLAN.md threat model) | planner, at plan time | 07-07 |
| AR-07-02 | T-07-29 | Noise with the per-instance key (sil's identity scheme); the API binds to all interfaces as for every sil instance (STACK: CI runners must firewall it); the tests dial 127.0.0.1 only (rationale in 07-10-PLAN.md threat model) | planner, at plan time | 07-10 |
| AR-07-03 | T-07-43 | synthetic data from a local `sil up` instance; kept in the scratch directory, never committed; the instance key file stays in t.TempDir (0600) as in 07-12 (rationale in 07-15-PLAN.md threat model) | planner, at plan time | 07-15 |
| AR-07-04 | T-07-50 | synthetic data from a local `sil up` instance on 127.0.0.1; kept under `$SCRATCH`, never committed; the env file under `.git/` holds only that path and a commit sha; 07-FINDINGS.md carries numbers on… (rationale in 07-16-PLAN.md threat model) | planner, at plan time | 07-16 |
| AR-07-05 | T-07-53 | synthetic data from a local `sil up` instance on 127.0.0.1; kept under `$SCRATCH`, never committed; the records and the README carry numbers only, no address, key or MAC (D-02) (rationale in 07-18-PLAN.md threat model) | planner, at plan time | 07-18 |

*Accepted risks do not resurface in future audit runs.*

---

## Security Audit Trail

| Audit Date | Threats Total | Closed | Open | Run By |
|------------|---------------|--------|------|--------|
| 2026-12-06 | 71 (66 applicable, 5 n/a from parked 07-17) | 66 | 0 | gsd-security-auditor (opus), ASVS L1 |

Non-blocking notes from the audit (no register gap):
1. `TestFanAnalyzeRunAbort/interrupted` (the T-07-25 regression test) is load-sensitive: it failed 2 of 3 local runs on its timing-window assertions only; the safety assertions (`leftAtFullSpeed`, `noLeak`) held. Track with the internal/cli flakes in deferred-items.md.
2. bench_failsafe_test.go:822 logs a raw `net.OpError` (may contain the board address) to terminal output only, in an opt-in bench test; committed files scan clean.
3. `TestRecoveryBandsHostConditions` is skipped in `make check` while `hostLegOpen` is set (owned by Phase 07.1, WR-01).
4. `apiclient.scrub` only trims; address redaction happens at the Meter/CLI layer. `TestPinDrift`'s hardware cross-check skips without the sibling repo.

---

## Sign-Off

- [x] All threats have a disposition (mitigate / accept / transfer)
- [x] Accepted risks documented in Accepted Risks Log
- [x] `threats_open: 0` confirmed
- [x] `status: verified` set in frontmatter

**Approval:** verified 2026-12-06
