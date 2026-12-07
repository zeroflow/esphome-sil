---
phase: 08-arctic-p12-calibration
plan: 02
subsystem: testing/fixtures
tags: [synthetic-truth, fixtures, fanlib, analyze, replay, pd-01, arctic-p12-pwm-pst]

requires:
  - phase: 08-arctic-p12-calibration
    provides: PD-01 (the measured P12 Pro replaces the plain P12 in fans/), from plan 08-01
provides:
  - testdata/fans-synthetic/arctic-p12-pwm-pst.toml, a byte copy of the shipped plain P12, sha256 pinned
  - TestSyntheticArcticPinned, which survives the library swap
  - 12 Go test files (13 path values) re-pointed from fans/ to the copy; no golden, pin or number changed
affects: [08-03, 08-06, 08-08]

plan_head_before: c3581d1473701f335c0ea3d3f861f8dec28c9d3b
plan_head_after: 4d1c38fedd53ef3abecf42a041a28423260e6733
actuals:
  tokens: 2900   # chars/4 over the realized diff of testdata/ internal/ uitest/ (11448 chars)
  tasks: 3
  commits: 3     # MEASURED: git rev-list --count c3581d1..4d1c38f (no other plan committed in between)

tech-stack:
  added: []
  patterns:
    - "synthetic regression truth lives outside the library in testdata/fans-synthetic, pinned by sha256 like testdata/fans-v0.1.0"
    - "re-pointing changes the path value only; identifiers (arcticFile, calArctic, arcticPath, arcticFan) stay"

key-files:
  created:
    - testdata/fans-synthetic/arctic-p12-pwm-pst.toml
    - testdata/fans-synthetic/README.md
    - internal/fanlib/synthetic_test.go
  modified:
    - internal/analyze/compare/compare_test.go
    - internal/analyze/compare/fitted_calibration_test.go
    - internal/analyze/fit/fit_test.go
    - internal/analyze/measure/measure_test.go
    - internal/analyze/report/report_test.go
    - internal/replay/replay_test.go
    - internal/engine/replay_equivalence_test.go
    - internal/cli/analyze_test.go
    - internal/fanlib/marshal_test.go
    - uitest/report_test.go
    - internal/model/fan_test.go

key-decisions:
  - "The synthetic Arctic is a byte copy (cmp-checked at copy time, sha256 e33c9afc7c6424afd0af5d5382187f5ff36ff35f13fa11f2e758c34024ed10a5 pinned in code and README), so no re-pointed test needed a changed number (P-13)"

requirements-completed: [CAL-01]

duration: 35min
completed: 2026-12-07
status: complete
---

# Phase 8 Plan 02: Synthetic Arctic truth outside the library Summary

**The plain Arctic P12 file now also lives byte for byte in testdata/fans-synthetic with a sha256 pin, and every analyze, replay, engine-equivalence, CLI, fanlib round-trip and browser-report test reads that copy, proven independent of fans/arctic-p12-pwm-pst.toml.**

## Performance

- **Duration:** 35 min (about 25 min of it waiting on race-enabled test runs)
- **Started:** 2026-12-07T16:41:27Z
- **Completed:** 2026-12-07T17:16:00Z
- **Tasks:** 3
- **Files modified:** 14 (3 created, 11 modified)

## Accomplishments

- `testdata/fans-synthetic/arctic-p12-pwm-pst.toml` is `cmp`-identical to the shipped file; `TestSyntheticArcticPinned` pins its sha256 and checks it loads as schema 2 with MinDuty 0.05 and MaxRPM 1800. The README states why the directory exists and the pin.
- Thirteen path values in twelve test files now point at the copy: compare (2), fit, measure, report, replay, engine replay equivalence, CLI analyze, fanlib marshal (2 values), browser report test, plus one comment in `internal/model/fan_test.go`. No identifier moved, no golden regenerated.
- Worktree proof: with `fans/arctic-p12-pwm-pst.toml` deleted, `./internal/analyze/...`, `./internal/replay/` and the CLI analyze tests pass (see Verification).
- PD-01 swap in plan 08-06 can now remove the plain P12 from `fans/` without moving any synthetic number.

## Task Commits

1. **Task 1: synthetic Arctic truth outside the library; compare tests judge against it** - `0b16af6` (test)
2. **Task 2: fit, measure, report, replay and replay equivalence read the synthetic Arctic** - `d9075d8` (test)
3. **Task 3: CLI, fanlib round trip and browser report test read the synthetic Arctic** - `4d1c38f` (test)

**Plan metadata:** the `docs(08-02)` commit that holds this SUMMARY, STATE.md, ROADMAP.md and REQUIREMENTS.md.

## Files Created/Modified

- `testdata/fans-synthetic/arctic-p12-pwm-pst.toml` - the synthetic truth, byte copy of the shipped plain P12
- `testdata/fans-synthetic/README.md` - why the directory exists, the sha256 line, "never edit"
- `internal/fanlib/synthetic_test.go` - `TestSyntheticArcticPinned`
- the eleven re-pointed test files listed in the frontmatter

## Verification

- `cmp -s fans/arctic-p12-pwm-pst.toml testdata/fans-synthetic/arctic-p12-pwm-pst.toml` exits 0; `TestSyntheticArcticPinned` passes.
- `git grep -n 'fans/arctic-p12-pwm-pst' -- internal/ uitest/ ':!internal/fanlib/fanlib_test.go' ':!internal/fanlib/fixtures_test.go' ':!internal/lifecycle/'` finds nothing. The only remaining hit under internal/ and uitest/ is internal/lifecycle/lifecycle_test.go:54, a path-traversal string literal that belongs to 08-08.
- Goldens unchanged: `git diff --exit-code c3581d1 -- internal/analyze/report/testdata/ internal/analyze/compare/testdata/` and P-14 (`fans/`, fanlib.go, fanlib_test.go, fixtures_test.go) both exit 0.
- Task 2 commit holds exactly its five files (acceptance check exits 0).
- `go test -race` of compare, fit (481 s), measure, report, replay, `TestReplayMatchesEngine`, cli (413 s), fanlib, model: ok. `go vet -tags sil_ui ./uitest/` ok, and Chrome was present so `make test-ui UI_RUN='^TestReportOffline$'` ran and passed (both subtests).
- Worktree proof (`/tmp/sil-0802-proof.*/wt`, detached at the Task 2 commit plus the uncommitted Task 3 edits applied as a patch, `fans/arctic-p12-pwm-pst.toml` removed, removed again afterwards):
  `go test -count=1 ./internal/analyze/... ./internal/replay/ && go test -count=1 -run 'Analyze|Fit|Verify|Report|Simulate|Real|Calibration' ./internal/cli/` gave `ok` for analyze/compare, firmwarecfg, fit, measure, meterline, recording, report, `ok` for internal/replay and `ok` for internal/cli, rc=0.
- `GOFLAGS=-p=1 make check` on the final commit 4d1c38f: rc=0 (fmt-check, vet, Go tests, C++ tests 140 passed 0 failed, sim_count 33 passed 0 failed).

## Decisions Made

None beyond the plan: the copy is byte-identical, so P-13 (no changed number) held without exception.

## Deviations from Plan

None to the code or the scope. Two execution notes:

**1. [Verify command] Task 2's engine `-run 'ReplayEquivalence'` matches no test**
- **Found during:** Task 2
- **Issue:** the plan's pattern exits 0 with `ok ... [no tests to run]` and proves nothing; the test in `internal/engine/replay_equivalence_test.go` is `TestReplayMatchesEngine`.
- **Fix:** ran `go test -race -count=1 -run '^TestReplayMatchesEngine$' -v ./internal/engine/` instead (both subtests pass). Later plans that copy the plan's verify line should use the real name.
- **Files modified:** none.

**2. [Flake under load] First worktree proof: `TestFanAnalyzeRunAbort/interrupted` failed**
- **Found during:** Task 3, worktree proof
- **Issue:** the run was started while two other heavy test jobs of mine were running (load average about 9). The test polls the fake meter on a real clock until segment 11 is queued, then sends SIGINT, and requires 9 to 12 `cmd` lines in `.invalid`; it saw 15 because the poll was starved. The same test passed in the main tree in the concurrent `./internal/cli/` run, reads the identical bytes through the same `arcticFan` constant, and is unrelated to the deleted file.
- **Fix:** none to the code. The proof was rerun on an idle host and passed (rc=0, `internal/cli` ok in 79 s). The test is load-sensitive by design (real-clock window); recorded here so a future flake is not blamed on the fixtures.
- **Files modified:** none.

**Total deviations:** 0 auto-fixed; 2 execution notes (a wrong verify pattern, a load flake).
**Impact on plan:** none on the result.

## Issues Encountered

- The race-enabled fit package takes about 8 minutes and the CLI package about 7 minutes, so the three tasks' verification dominated the wall time. `make check` was run once, on the final commit, as the plan asks.
- The plan base file `reports/08/0802.base` is under the gitignored `reports/`; it exists on disk only, which is what the plan's diff checks need.

## Known Stubs

None.

## Threat Flags

None. Only test fixtures and test paths changed; no network, auth or schema surface.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 08-03 can run its swap dry run: the analyze, replay and CLI analyze suites no longer need `fans/arctic-p12-pwm-pst.toml`. The e2e package, tests/silbench.py and the remaining `fanlib.DefaultFan` users are still 08-03's.
- 08-08 owns the `internal/lifecycle/lifecycle_test.go` string literal and the uitest default-fan literals; 08-06 owns the library-fact tests (fanlib_test.go, fixtures_test.go), README.md and the swap itself.

## Self-Check: PASSED

- FOUND: testdata/fans-synthetic/arctic-p12-pwm-pst.toml, testdata/fans-synthetic/README.md, internal/fanlib/synthetic_test.go
- FOUND commits: 0b16af6, d9075d8, 4d1c38f (`git log --oneline --grep='(08-02)'`)

---
*Phase: 08-arctic-p12-calibration*
*Completed: 2026-12-07*
