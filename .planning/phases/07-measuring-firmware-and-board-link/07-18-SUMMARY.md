---
phase: 07-measuring-firmware-and-board-link
plan: 18
subsystem: testing
tags: [e2e, host-leg, known-miss, close-out, anlz-07, gap-closure, carry]

# Dependency graph
requires:
  - phase: 07-measuring-firmware-and-board-link
    provides: "07-16: the one measured host leg after the harness fix (31 of 32 rows within band, stop.duty provenance unobservable) and the maintainer decision `carry`"
provides:
  - "knownRecoveryMisses carries stop.duty (fitted 0.05) with cause, owner (Phase 7.1) and decision date"
  - "TestMeterRecoveryKnownMisses subtest 'carried list of 07-18' pins what the committed list does to the measured 07-16 rows"
  - "ANLZ-07 ticked in REQUIREMENTS.md with the carried item and the open F-01 replay-entry half named in its note"
  - "07-FINDINGS.md '## ANLZ-07 close-out (07-18)' with '### F-01 status after the close-out'; deferred-items.md and STATE.md close the count-path item with its real cause and open the F-01 replay-entry half with its owner"
  - "analyze/README.md 'Known state' paragraph no longer attributes the misses to the host twin's count path"
affects: [phase-7.1, ANLZ-07, 07-17]

# Actuals (#2632): chars/4 over the realized diff (git diff plan_head_before..HEAD, 40216 chars), not a harness token count
actuals:
  tokens: 10054
  tasks: 2
  commits: 2
plan_head_before: eaac3db8dbc86dc8c5b66037c4558cfc81a264ff
plan_head_after: 0b400c6371bfa58dfb9d60c87b73c123886f5332

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Pin a carried known-miss list by replaying the measured rows of the recorded run through the pure classifier against the committed list (07-12 precedent: classification unit-tested against recorded numbers) instead of re-running a 25 min leg"

key-files:
  created: []
  modified:
    - e2e/meter_recovery_test.go
    - e2e/meter_recovery_known_test.go
    - .planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md
    - .planning/REQUIREMENTS.md
    - .planning/STATE.md
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md
    - analyze/README.md

key-decisions:
  - "Followed only the `carry` branch of the recorded decision (`Decision (07-16): carry`, no `ANLZ-07 tick (07-16): no`): stop.duty is a named known item owned by Phase 7.1 and ANLZ-07 is ticked with it named in the note"
  - "The host leg was not run again; the evidence of the leg is the one run of 07-16, the classification of its rows is pinned by the subtest"
  - "07-17 was neither activated, executed nor edited; it stays status: superseded as the starting point of Phase 7.1"

patterns-established:
  - "A carried known miss is recorded with cause, owner and decision date next to its entry, and the records say that the leg was not run again"

requirements-completed: [ANLZ-07]

coverage:
  - id: D1
    description: "The stop.duty miss of the measured 07-16 host leg is a named known item in knownRecoveryMisses, and the committed list classifies the measured rows as one known, none unexpected, none cleared"
    requirement: "ANLZ-07"
    verification:
      - kind: unit
        ref: "e2e/meter_recovery_known_test.go#TestMeterRecoveryKnownMisses/carried_list_of_07-18 (go test -tags sil_e2e -run '^TestMeterRecoveryKnownMisses$', RED first, then PASS)"
        status: pass
      - kind: other
        ref: "GOFLAGS=-p=1 make check on the tree of commit d171a52, exit 0"
        status: pass
    human_judgment: false
  - id: D2
    description: "ANLZ-07 stands on record as far as it was measured and decided (ticked, stop.duty carried, F-01 replay-entry half open with an owner)"
    requirement: "ANLZ-07"
    verification:
      - kind: other
        ref: "Task 2 verify lines (tick and traceability row, note content, close-out section, deferred-items and STATE entries, README hunk, records commit file set), all exit 0"
        status: pass
    human_judgment: true
    rationale: "Whether the recorded state is what the maintainer meant by `carry`, and the acknowledgement of the open F-01 replay-entry half, are the maintainer's (plan Task 2 human-check)"

# Metrics
duration: 16 min of execution (2026-12-05T22:16Z to 22:33Z, of which the one gate run took 14 min)
completed: 2026-12-05
status: complete
---

# Phase 7 Plan 18: ANLZ-07 close-out after decision carry Summary

**The stop.duty provenance miss of the one measured host leg (07-16) is a named, test-pinned known item owned by Phase 7.1, ANLZ-07 is ticked with it named, and the records no longer blame the host twin's count path; the host leg was not run again and the F-01 replay-entry half stays open.**

## Performance

- **Duration:** about 16 min (2026-12-05T22:16Z to 22:33Z); the single gate run is 14 min of that
- **Tasks:** 2 of 2
- **Files modified:** 7 (`e2e/meter_recovery_test.go`, `e2e/meter_recovery_known_test.go`, `07-FINDINGS.md`, `REQUIREMENTS.md`, `STATE.md`, `deferred-items.md`, `analyze/README.md`)
- **SCRATCH / PLAN_HEAD_BEFORE:** `SCRATCH=/tmp/claude-1002/s/070317073960/scratchpad/07-18`, `PLAN_HEAD_BEFORE=eaac3db8dbc86dc8c5b66037c4558cfc81a264ff` (env file `$(git rev-parse --git-path sil-07-18.env)`, never committed)

## Decision read (Task 1 step 0)

- `Decision (07-16): carry`. `ANLZ-07 tick (07-16): no` is absent, so the tick stands.
- `Outcome (07-16): residual: stop.duty`.
- Steps done: (0) and (2) of Task 1, then Task 2 (1) to (6). Steps (1), (3), (4), (5) belong to other decisions and were not done.
- The one missed row of the 07-16 "Recovery rows" table is `stop.duty` (truth 0.05, fitted 0.05, band 0.01; provenance unobservable, gap 15.5 noise variances against FlatDelta 20). Its cause is stated in "### stop.duty" of 07-16, so the stop rule of step (2) did not apply. 07-16 left no entry on the list, so none was altered.

## Accomplishments

- `knownRecoveryMisses` holds `{Path: "stop.duty", Fitted: 0.05}`, with the cause as recorded, the owner (Phase 7.1, replay-entry half of F-01) and the decision date 2026-12-05 in its comment. The comment also names the judged paths that are not measured although their row is inside the band: none (the Outcome line lists `stop.duty` only), and says the list cannot express such a path while `fit.ProvenanceRows` of the parked 07-17 would.
- Subtest "carried list of 07-18" of `TestMeterRecoveryKnownMisses` classifies the measured rows (the missed `stop.duty` row plus rows within band) against the package's committed list: one known, none unexpected, none cleared. It was run RED first against the empty list (`stop.duty` unexpected), then GREEN.
- Records: ANLZ-07 ticked and its traceability row `Complete: host leg carries a named known item (stop.duty provenance ...), owner Phase 7.1`; one `ANLZ-07 note (2026-12-05)` line (cause: the harness pinned SIL_FAN_DIR to the v0.1.0 fixtures; fix and guard of 07-16; the decision; `stop.duty`; the open replay-entry half); the count-path gap item and its 07-15 diagnosis entry marked DONE in deferred-items.md and STATE.md with the real cause; the open "F-01 replay-entry half" entry in both; the forced-proceed BLOCKER narrowed in the plan's words; the 2026-11-16 Branch C line marked superseded and done; the decision line `[Phase 07]: 07-16/07-18:`.
- 07-FINDINGS.md: closing line in "Host leg of ANLZ-07 (07-12, 2026-11-15)" and "## ANLZ-07 close-out (07-18)" with "### F-01 status after the close-out" (truth verdict on the host recording: `start_duty` 0.08 fails against 0.02, `stop_duty` 0 passes, `rms_windowed` 93.49 fails).
- `analyze/README.md`: only the "Known state" paragraph changed (one hunk against `plan_head_before`).
- The host leg was NOT run again, as the carry branch of the plan says.

## Task Commits

1. **Task 1: carry the stop.duty miss as a named, test-pinned known item** - `d171a52` (test)
2. **Task 2: records for the decision** - `0b400c6` (docs; REQUIREMENTS.md, STATE.md, 07-FINDINGS.md, deferred-items.md, analyze/README.md)

**Plan metadata:** the commit of this SUMMARY, STATE.md and ROADMAP.md follows and is not counted in `commits: 2`, which was measured with `git rev-list --count eaac3db..0b400c6`.

## Gate and test runs (every run, with exit status)

| # | Command | Tree | Exit | Notes |
|---|---------|------|------|-------|
| 1 | `go test -tags sil_e2e -count=1 -timeout 10m -run '^TestMeterRecoveryKnownMisses$' -v ./e2e/` | new subtest, list still empty | 1 | RED as intended: `stop.duty` unexpected, `carried_list_of_07-18` FAIL |
| 2 | `gofmt -l e2e/` | with the list entry | 0 | no output |
| 3 | same go test as #1 | list entry added | 0 | all five subtests PASS |
| 4 | `go vet -tags sil_e2e ./e2e/` | same | 0 | |
| 5 | `GOFLAGS=-p=1 make check` | tree of `d171a52` (run before the commit; clean otherwise except the untracked files and config.json the orchestrator told me to leave) | 0 | 2026-12-05T22:17:02Z to 22:31:02Z (14 min); load average 0.8 at start; `internal/analyze/fit` 449.5 s; no `FAIL` line in the log; the only run, so no repeated attempts; log at `$SCRATCH/gate1.log` (not committed) |
| 6 | the go test of #1, again after the commit (Task 1 verify) | `d171a52` | 0 | `carried_list_of_07-18` PASS |
| 7 | Task 1 verify lines: env file, decision line, list covers missed rows, list diff against `plan_head_before`, protected-path `git diff --exit-code` (internal/, components/, firmware, protocol, tests, fans, testdata, cmd, go.mod, go.sum, Makefile, harness_test.go, meter_test.go, meter_recovery_diag_test.go), clean `e2e/ internal/ Makefile` | `d171a52` | 0 each | the host-leg-run line prints "no host-leg run in this branch" |
| 8 | Task 2 verify lines: tick and traceability row, note content (SIL_FAN_DIR, replay-entry half, `stop.duty`), close-out section and F-01 sub-part, deferred-items and STATE entries, `[Phase 07]: 07-16/07-18:` line, README single dated paragraph and `sil fans`, one README hunk, records-commit file set, clean tree | `0b400c6` | 0 each | the decision line was added to STATE.md after the first run of these lines missed it, before the commit |

No host-leg run (`make e2e-meter-recovery`) was started in this plan.

## Files Created/Modified

- `e2e/meter_recovery_test.go` - `knownRecoveryMisses` comment and the one `stop.duty` entry; `classifyRecovery` and the type untouched
- `e2e/meter_recovery_known_test.go` - subtest "carried list of 07-18"
- `.planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md` - closing line and "## ANLZ-07 close-out (07-18)"
- `.planning/REQUIREMENTS.md` - ANLZ-07 tick, traceability row, note, footer
- `.planning/STATE.md` - Pending Todos, Blockers/Concerns, one decision line
- `.planning/phases/07-measuring-firmware-and-board-link/deferred-items.md` - two count-path entries DONE, one open F-01 entry
- `analyze/README.md` - "Known state" paragraph

## Decisions Made

- Only the `carry` branch was done; no step of `close` or `fit-change-now` was started. 07-17 was not activated, executed or edited (`git diff eaac3db -- 07-17-PLAN.md` is empty; it keeps `status: superseded`).
- `requirements.mark-complete` was not run: REQUIREMENTS.md was edited by hand per Task 2 step (2) and P-14 (tick, traceability row with the carried item inside the cell, and the note), and the tool would rewrite the traceability cell.

## Deviations from Plan

None - plan executed exactly as written for the `carry` branch.

One order detail, not a deviation of substance: the first run of the Task 2 verify lines showed the `[Phase 07]: 07-16/07-18:` decision line absent from STATE.md; it was added before the records commit and the lines were run again (row 8).

## Issues Encountered

- None blocking. The gate was green on its first and only run, so the three-run limit never came into play.

## Known Stubs

None. No placeholder or unwired data in the files changed. The carried `stop.duty` entry is an intentional, recorded known item, not a stub.

## Threat Flags

None. Test code and docs only; no new network endpoint, auth path, file access pattern or schema at a trust boundary.

## For the maintainer's acknowledgement: the open F-01 replay-entry half

ANLZ-07 is ticked on `carry`. That tick does not close F-01. The replay-entry half stays OPEN, owner Phase 7.1: fit, verify and report still replay a running-entry recording from rest, `hostLegOpen` stays set (the offline twin stays skipped in `make check`), and on the true Arctic's host recording verify fails `start_duty` 0.08 (limit 0.02) and `rms_windowed` 93.49. The parked `07-17-PLAN.md` (`status: superseded`, never executed) is the starting point. Also open and recorded: the `stop.duty` entry in `knownRecoveryMisses` is to be removed when that item closes; the 07-16 gate runs before its commits A and B remain unverified (see 07-16-SUMMARY.md), and the `GOFLAGS=-p=1 make check` of this plan on `d171a52` was green (the `d171a52` tree contains those commits).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- Phase 7 plans are done except the parked 07-17 (not scheduled). Phase 7.1 (model iteration, F-04/F-05, F-02 residual) now also starts from the F-01 replay-entry half and 07-17.
- The maintainer keeps the F-01 item open or orders the follow-up (plan human-check).

---
*Phase: 07-measuring-firmware-and-board-link*
*Completed: 2026-12-05*

## Self-Check: PASSED

Files found: both e2e files, this SUMMARY, 07-FINDINGS.md, analyze/README.md. Commits found: d171a52, 0b400c6. 07-17-PLAN.md unchanged and still `status: superseded`.
