---
phase: 06-fan-analyze-offline-core
plan: 12
subsystem: analysis
tags: [go, cli, gap-closure, wr-01, w4, anlz-02, anlz-03, anlz-04, anlz-05, anlz-06]

requires:
  - phase: 06-fan-analyze-offline-core
    provides: "06-09 CR-01 and WR-02, 06-10 whole-recording stop profile, 06-11 floor-only start_latency and verdict attribution"
provides:
  - "apperr code input_write_refused (ExitFailed): simulate, fit and report refuse an --out that is one of their own inputs (os.SameFile: symlink, hard link, other spelling), before any read or write, also with --force-library"
  - "README documents the gap fixes and lists input_write_refused in the exit 1 row"
  - "REQUIREMENTS.md ANLZ-02..06 Complete again, on green gates; 06-REVIEW-DISPOSITION.md fully triaged (5 fixed, 7 deferred); deferred-items.md gap-closure section"
affects: [07-fan-analyze-run, 08-hil-calibration]

actuals:
  tokens: 3600
  tasks: 3
  commits: 7
plan_head_before: 1bf6cc3dd83d771ba53ba10131e168f2abf4f497
plan_head_after: c6f5445f53547ae41e44bbe4d456060b2ac2850d
commits: 7

tech-stack:
  added: []
  patterns:
    - "a verb that writes --out names every file it reads as a role and refuses os.SameFile matches before it reads anything"

key-files:
  created:
    - internal/cli/analyze_outpath_test.go
  modified:
    - internal/apperr/codes.go
    - internal/cli/libguard.go
    - internal/cli/analyze_fit.go
    - internal/cli/analyze.go
    - internal/cli/analyze_report.go
    - README.md
    - .planning/REQUIREMENTS.md
    - .planning/STATE.md
    - .planning/phases/06-fan-analyze-offline-core/06-REVIEW-DISPOSITION.md
    - .planning/phases/06-fan-analyze-offline-core/deferred-items.md

key-decisions:
  - "input_write_refused is its own stable code, exit 1 (A-WR01-CODE), next to library_write_refused"
  - "Gates were run before any planning record was edited; ANLZ marks, dispositions and deferred items were recorded only afterwards (T-06-31)"

requirements-completed: [ANLZ-02, ANLZ-03, ANLZ-04, ANLZ-05, ANLZ-06]

coverage:
  - id: D1
    description: "fit refuses --out equal to its recording or --base; simulate refuses the fan and a --plan file; report refuses fan, --fit, --holdout, --base, --tolerance; symlink, hard link, spelling and --force-library are refused; a new out, another directory and the built-in plan names pass; input bytes unchanged and no .sil-write-* file"
    requirement: ANLZ-04
    verification:
      - kind: integration
        ref: "internal/cli/analyze_outpath_test.go#TestFanAnalyzeOutIsInput"
        status: pass
    human_judgment: false
  - id: D2
    description: "Built binary refuses fit --out rec.ndjson on its own recording (exit 1, input_write_refused, role recording, bytes unchanged)"
    requirement: ANLZ-04
    verification:
      - kind: manual
        ref: "smoke run below, step 7"
        status: pass
    human_judgment: false
  - id: D3
    description: "ANLZ-03 replay equals the engine: no new work; TestReplayMatchesEngine re-ran green inside make check"
    requirement: ANLZ-03
    verification:
      - kind: integration
        ref: "make check (go test -race ./...)"
        status: pass
    human_judgment: false
---

# Phase 6 Plan 12: Out-is-an-input guard and Phase 6 closure Summary

**simulate, fit and report refuse an --out that is one of their own inputs (input_write_refused, exit 1, os.SameFile), the gap fixes are documented, every gate is green, and ANLZ-02..06 are Complete again.**

## What was done

- **Task 1 (tracer, WR-01 / W4):** `fit rec.ndjson --out rec.ndjson` is refused before the recording is read; `input_write_refused` is registered in `apperr.Registry` (exit 1). Commits fe96c03 (RED), 3bb6a0b (GREEN; also covers --base).
- **Task 2 (expansion):** simulate (fan, --plan file) and report (fan, --fit, --holdout, --base, --tolerance) use the same check; README gets the exit-code row, the --out rule, the 0.005 cmd-duty rule, the nothing-to-score rule and the floor-only start_latency (`start_latency.k = 0`). Commits b99352d (RED), e23ded7, 0d98aa5.
- **Task 3 (closure):** gates, then the four planning-record edits, in commit c6f5445.

Tasks 1 and 2 were already committed when this run started (a resume). Their acceptance criteria were re-checked against the code and all hold: the code is in codes.go and libguard.go, `TestFanAnalyzeOutIsInput` passes every row of the behavior list, `go test ./internal/apperr/` passes, the README greps print the exit-code row, the --out sentence, `start_latency.k = 0` and the 0.005 sentence, and the test(06-12) commits are older than their fix commits.

## Gates (all in the 06-12 worktree, Go 1.27.3 from ~/.local/bin)

| Gate | Result | Duration |
|------|--------|----------|
| `make check` | first run FAIL: `internal/engine` `TestEngineSetButtonSendsOneFrameAtTheEdge` (engine_test.go:833, "Snapshot.Buttons[usr1] is true after the up"), a timing flake of the known engine family, no engine file touched; re-run once: PASS (fmt-check, vet, go test -race all packages, test-cpp) | re-run 194 s; first run duration not recorded |
| `go test -tags sil_ui -count=1 -run Report ./uitest/` | PASS (TestReportOffline, both subtests, ran, not skipped) | 2 s |
| `SIL_ANALYZE_SEEDS=20 go test -count=1 -timeout 30m -run '^TestRecoveryThresholds$' ./internal/analyze/fit/` | PASS | 87 s |

No band, tolerance, plan or seed was changed.

## Smoke run (built binary, fresh temp directory, fans/arctic-p12-pwm-pst.toml)

Exit codes in order: **2, 0, 0, 0, 0, 0, 1**.

1. verify on a recording whose only line is `{}`: exit 2, `recording_invalid` ("line has no \"k\"", file bad.ndjson, line 1), no `panic:`
2. simulate default, seed 21: 0
3. fit --base arctic: 0
4. simulate holdout, seed 121: 0
5. verify fitted on the hold-out: 0 (`"pass":true`)
6. report with --holdout and --base: 0, report.html written (96052 bytes)
7. fit --out equal to the recording: 1, `input_write_refused`, role recording, recording unchanged (cmp), no `.sil-write-*` file

## Planning records

- REQUIREMENTS.md: ANLZ-02, 03, 05, 06 restored to `[x]` and Complete; ANLZ-04 had been restored earlier (06-10) and was only verified. ANLZ-07 stays `[ ]` and Pending. `git diff e2141e3^ -- .planning/REQUIREMENTS.md` shows only the amended ANLZ-07 wording line and the "Last updated" footer (both from c43046a, kept as they are). No "Gaps Found" remains.
- 06-REVIEW-DISPOSITION.md: CR-01 (06-09, 6eee951), WR-01 (06-12, 3bb6a0b and e23ded7), WR-02 (06-09, 5b68d9f; dwell-spacing warning not added), WR-03 (06-11, d448735), WR-04 (06-11, 89ad2f3) fixed; IN-01..IN-07 deferred with the reason in the Source cell; open 0, total 12.
- deferred-items.md: new "Gap closure (06-09..06-12)" section with W2, W3, the W1 residual margin (Arctic seed 21 at 23.3 against FlatDelta 20), Arctic seed 28 (06-10 asked 06-12 to record it), WR-02's dwell warning, IN-01..IN-07 (IN-06 = W7), and the one-off engine flake. It states that per D-34 the synthetic seed and margin items are not Phase 6 work any more and are revisited on real data in Phase 7.
- STATE.md: the 06-08 blocker line is updated; the 2026-11-13 line above it is untouched. The Current Position, plan counter, progress bar and roadmap progress were NOT advanced by this run (see below).

## Deviations from Plan

- **Acceptance criterion replaced (coordinator instruction, c43046a scope correction):** "`git diff e2141e3^ -- .planning/REQUIREMENTS.md` prints nothing" became "the diff shows only the ANLZ-07 wording line and the footer line". It holds.
- **[Rule 3 - environment] Worktree:** the original worktree was auto-removed and was branched from the wrong base; this run used a new worktree `.claude/worktrees/agent-06-12` on branch `worktree-agent-06-12` created from `claude/main` (c43046a) with the coordinator's approval.
- **Known flake re-run once** (see gates), as the plan allows.
- **Commit count:** `commits: 7` is measured from `plan_head_before` (1bf6cc3, the parent of fe96c03; the ledger file did not exist because this was a resume, so the base was reconstructed). The 7 include c43046a (the maintainer's scope-correction commit, not made by this plan); the plan's own commits are the five task commits and c6f5445, plus this SUMMARY commit after it.

No auth gates. No stubs introduced. Threat flags: none beyond the plan's register (T-06-29 mitigated and tested; T-06-30 accepted).

## Not done by this run

STATE.md position fields, the metrics table, progress counters, ROADMAP.md plan progress and `requirements mark-complete` were not touched: the brief scoped STATE.md to the one blocker line and the ROADMAP phase sections were off limits, and the requirement marks were done by hand as the plan specifies. The orchestrator should run the state and roadmap advance (`state.advance-plan`, `roadmap.update-plan-progress 06`) when it merges.

## Self-Check: PASSED

Files found: internal/cli/analyze_outpath_test.go, internal/cli/libguard.go, internal/apperr/codes.go, README.md, the four planning records. Commits found: fe96c03, 3bb6a0b, b99352d, e23ded7, 0d98aa5, c6f5445.
