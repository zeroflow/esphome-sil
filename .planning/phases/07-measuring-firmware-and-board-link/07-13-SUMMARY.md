---
phase: 07-measuring-firmware-and-board-link
plan: 13
subsystem: measuring-firmware
tags: [esphome, firmware-guard, offline-build, yaml-lint, golden, tdd]

requires:
  - phase: 07-measuring-firmware-and-board-link
    provides: "07-04 firmware (meter-common.yaml, meter-c6.yaml, build.sh, toolchain cache) and the pins/xcheck decisions"
  - phase: 07-measuring-firmware-and-board-link
    provides: "07-01 meterline entity constants"
provides:
  - "analyze/firmware/build.sh --offline-check and make analyze-firmware-offline-check (MEAS-04 proof, refuses without the toolchain cache, never fetches)"
  - "internal/analyze/firmwarecfg (test-only package): TestBuildScript, TestFirmwareConfig (45 mutation subtests), TestPinDrift"
  - "analyze/firmware/pins-rev4.0b.golden: pin table and stock_ports of the 07-04 decision with source ref and sha256"
affects: [07-06, 07-07, 07-10, 07-12]

actuals:
  tokens: 14200
  tasks: 3
  commits: 6

plan_head_before: 92fd07da6bc2061c9f6bc4566f19886af2d03aea
plan_head_after: 5e975f73eca42dff7d7c8dec2b99059da0459369

tech-stack:
  added: []
  patterns:
    - "Test-only Go package (no non-test file) that reads analyze/firmware/** through a repo-root helper"
    - "Rule checks over yaml.Node trees with one mutation subtest per rule: a rule that fails on the committed YAML is a firmware defect, never weakened"
    - "build.sh tested without docker through ANALYZE_DRY_RUN=1 on a temp copy without secrets.yaml and a temp SIL_ANALYZE_CACHE"

key-files:
  created:
    - internal/analyze/firmwarecfg/firmwarecfg_test.go
    - analyze/firmware/pins-rev4.0b.golden
  modified:
    - analyze/firmware/build.sh
    - Makefile
    - analyze/README.md

key-decisions:
  - "--offline-check forces a real recompile by appending an esphome: comment (device comment) to the staged meter-c6.yaml, not a YAML comment line: a YAML comment leaves the parsed configuration unchanged, and ESPHome only relinked in 1.9 s without compiling"
  - "The offline check writes only to the shared cache build tree and never to analyze/firmware/build/ (the flashing output); the shared flock serialises it with a maintainer build"
  - "TestPinDrift runs its hardware-package comparison last in the parent test, so it reports SKIP (not a hidden subtest skip) only when git, ../wifi-fancontroller or both refs are missing"

requirements-completed: []  # MEAS-02, MEAS-03 and MEAS-04 are also declared by sibling plans of phase 7 without a SUMMARY yet; the shared-ID gate leaves them open

coverage:
  - id: D1
    description: "make analyze-firmware-offline-check recompiles the measuring firmware with --network none after a change of the staged YAML, and refuses with exit 1 naming the missing cache otherwise"
    requirement: MEAS-04
    verification:
      - kind: integration
        ref: "ANALYZE_SECRETS=example make analyze-firmware-offline-check (exit 0, real recompile, 3.9 s, --network none); TestBuildScript/offline_check_refuses_without_cache"
        status: pass
    human_judgment: false
  - id: D2
    description: "build.sh network choice (bridge only while the toolchain is absent), pinned image equal to fwbuild.Image, --pull=never, secrets refusal and no secret value in output are pinned without docker"
    requirement: MEAS-04
    verification:
      - kind: unit
        ref: "internal/analyze/firmwarecfg#TestBuildScript (7 subtests, -race)"
        status: pass
    human_judgment: false
  - id: D3
    description: "The fail-safe wiring, the no-flash-write configuration and the measurement defaults of meter-common.yaml and meter-c6.yaml cannot drift: every rule has a mutation subtest that fails when the rule is not enforced"
    requirement: MEAS-02
    verification:
      - kind: unit
        ref: "internal/analyze/firmwarecfg#TestFirmwareConfig (committed YAML plus 45 mutation subtests, -race)"
        status: pass
    human_judgment: false
  - id: D4
    description: "The pin table and the stock cross-check layout of meter-c6.yaml are tied to the golden, and the golden to the product hardware package at its pinned ref"
    requirement: MEAS-03
    verification:
      - kind: unit
        ref: "internal/analyze/firmwarecfg#TestPinDrift (ran, not skipped, on this host; 9 YAML, 2 golden, 1 sha and 1 hardware mutation)"
        status: pass
    human_judgment: false

duration: 25min
completed: 2026-11-15
status: complete
---

# Phase 07 Plan 13: Guards for the measuring firmware Summary

**`make analyze-firmware-offline-check` recompiles the C6 firmware with the network off (3.9 s), and three tests in the test-only package `internal/analyze/firmwarecfg` pin build.sh, the firmware YAML's fail-safe and no-flash-write rules (45 mutations) and the pin table against a golden checked with `git show` of the product hardware package.**

## Performance

- **Duration:** about 25 min
- **Completed:** 2026-11-15
- **Tasks:** 3 (tracer, auto TDD, auto TDD)
- **Files:** 5 (2 created, 3 modified)

## Offline check (MEAS-04), measured on this host

| Run | Result |
|-----|--------|
| `ANALYZE_SECRETS=example make analyze-firmware-offline-check` with a YAML comment line appended to the staged file (the plan's wording) | exit 0 in 1.9 s, `config_hash` unchanged: nothing was compiled, only relinked |
| Same target with the device comment changed (as committed) | exit 0 in **3.9 s**, `--network none`, `config_hash` changed, "Compiling app", "Successfully compiled program" |
| `analyze/firmware/build/firmware.{factory,ota}.bin` before and after | sha256 identical (the target does not write the flashing output) |

## TDD record

| Task | RED (commit) | GREEN (commit) |
|------|--------------|----------------|
| 1 | `8480f37`: 3 of 7 TestBuildScript subtests fail (`usage: build.sh [--config]`, exit 2) | `0bb909b` |
| 2 | `98cb618`: 45 mutation subtests fail ("no rule bites") | `ecde286` |
| 3 | `af79a4a`: golden plus 12 TestPinDrift subtests fail ("no drift") | `5e975f7` |

No REFACTOR commit. The plan is `type: execute`, so no `check tdd-red-evidence` record was persisted; each RED was a failure of the named test on the planned assertion, not a build or discovery error.

## Accomplishments

- `build.sh --offline-check`: refuses (exit 1) naming `<cache>/cache/idf/frameworks` and `make analyze-firmware`, never fetches; otherwise stages as a build does, forces `--network none`, takes the flock, exits with the compile status; `ANALYZE_DRY_RUN=1` prints its argv.
- `TestBuildScript`: bridge only without the toolchain cache, none with it, image equal to `fwbuild.Image` with `--pull=never`, refusal without secrets (names `secrets.example.yaml`), offline-check refusal and its `none` argv, and no placeholder secret value in the output of the build, offline-check and `--config` modes. It runs on a temp copy without `secrets.yaml`, so a maintainer's real file cannot change a result.
- `TestFirmwareConfig`: rules over yaml.Node trees for forbidden keys (fan, restore_mode, on_boot and eight provisioning or network components), `restore_value`, Wi-Fi and API defaults, the `not api.connected state_subscription_only` disconnect fail-safe and its call, the meterline entity names, the stock `pulse_counter` (use_pcnt, interval, `filters: - multiply: 0.5`), `allow_other_uses` on exactly the shared pins, ledc channel and 25 kHz, the package file free of platform parts, and one `fan_meter` block with four complete ports.
- `TestPinDrift` with `pins-rev4.0b.golden`: YAML against golden (pins, frequency, inversion, tach mode, factor, interval, `stock_ports`), golden against `git show dev:hardware-rev-4.0a.yaml`, and the recorded sha256 (`04b453c1...`, same on both refs).
- `make check` passes (3 min 21 s); neither analyze-firmware target is a prerequisite; `go.mod` and `go.sum` unchanged.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] A YAML comment line does not make the offline check recompile**
- **Found during:** Task 1, the real run
- **Issue:** the plan appends "one comment line" to the staged meter-c6.yaml. ESPHome hashes the parsed configuration, so the run took 1.9 s with an unchanged `config_hash` and compiled nothing; the target would have proved nothing about an offline rebuild.
- **Fix:** the target appends `esphome: comment: "offline-check <epoch>"` to the staged copy (a package merge folds it into the existing `esphome:` block). The repository file is never touched. The code comment records the measurement.
- **Files modified:** `analyze/firmware/build.sh`, wording in `Makefile` and `analyze/README.md`
- **Verification:** second run 3.9 s with a new `config_hash` and "Compiling app", `--network none`
- **Commit:** `0bb909b`

**2. [Rule 2 - Missing critical] Guard that the check really exercises the rebuild**
- **Found during:** Task 1
- **Issue:** the stale-link case above would have gone unnoticed by TestBuildScript, because dry-run exits before staging.
- **Fix:** none beyond deviation 1; the real run is recorded in this SUMMARY and the staging line is commented. Not testable without docker.
- **Commit:** `0bb909b`

---

**Total deviations:** 1 auto-fixed (Rule 1), 1 noted. **Impact:** none on scope; both inside the plan's files. build.sh already resolved every path from its own directory, so no path change was needed.

## Issues Encountered

None. No rule failed on the committed YAML, so no checkpoint was needed. The known `internal/engine` flakes did not appear in `make check`.

## Known Stubs

None.

## Threat Flags

None. The plan's register (T-07-34 to T-07-37, T-07-SC) is mitigated: TestFirmwareConfig and TestPinDrift run in every `make check`, `--network none` is pinned, no secret reaches the output, and no dependency was added.

## Next Phase Readiness

- 07-10 (host twin) can add `meter-host.yaml`; `TestFirmwareConfig` already forbids a `fan_meter` key or platform part in `meter-common.yaml`.
- 07-12 can use `make analyze-firmware-offline-check` as the offline gate.
- A firmware change on a 07-06 or 07-07 spike route (R-S0-PINS, R-S1-FILTER, R-S1-XCHECK, R-S5-LEDC, R-S4-FLASH) must edit the YAML and, for pins or the stock layout, `pins-rev4.0b.golden` in the same commit, or these tests fail.
- The offline check leaves an example-secrets compile in the shared `<cache>/build`; a later `make analyze-firmware` with real secrets rebuilds and copies its own output, so the flashing image is unaffected.

## Self-Check: PASSED

- Created files exist: `internal/analyze/firmwarecfg/firmwarecfg_test.go`, `analyze/firmware/pins-rev4.0b.golden`.
- Commits `8480f37`, `0bb909b`, `98cb618`, `ecde286`, `af79a4a`, `5e975f7` exist; `git rev-list --count 92fd07d..HEAD` = 6 before this SUMMARY.
- Acceptance criteria re-run: TestBuildScript, TestFirmwareConfig (45 mutations) and TestPinDrift pass under -race; `grep -E '^check:' Makefile | grep -c analyze-firmware` prints 0; `analyze/README.md` names `make analyze-firmware-offline-check`; `git diff --exit-code go.mod go.sum` clean; `make check` exit 0.
