---
phase: 06
review: 06-REVIEW.md
titles: json
findings:
  - id: CR-01
    severity: critical
    disposition: open
    title: "Recording header line without \"k\" panics with a nil dereference"
  - id: WR-01
    severity: warning
    disposition: open
    title: "Output paths are not checked against the command's own inputs"
  - id: WR-02
    severity: warning
    disposition: open
    title: "Reader never checks that a cmd line agrees with the plan segment it names"
  - id: WR-03
    severity: warning
    disposition: open
    title: "start_latency is judged against the t90 repeatability"
  - id: WR-04
    severity: warning
    disposition: open
    title: "verify maps every Verify error to a fan-file error"
  - id: IN-01
    severity: info
    disposition: open
    title: "`decimate` is dead production code"
  - id: IN-02
    severity: info
    disposition: open
    title: "The tail-window nominal is copied three times"
  - id: IN-03
    severity: info
    disposition: open
    title: "A raw U+2060 character in the source"
  - id: IN-04
    severity: info
    disposition: open
    title: "Help text of `fan-analyze` is stale"
  - id: IN-05
    severity: info
    disposition: open
    title: "`Recording.Gaps` can overflow on a hostile file"
  - id: IN-06
    severity: info
    disposition: open
    title: "The calibration tests that guard the default tolerance are skipped by default"
  - id: IN-07
    severity: info
    disposition: open
    title: "`recording.Roles` is an exported mutable slice, and `fit.Run` is a very long function"
open: 12
total: 12
recorded: 2026-11-13T12:14:20.012Z
---

# Phase 06: Code Review Disposition

| Finding | Severity | Disposition | Source |
|---------|----------|-------------|--------|
| CR-01 | critical | open | - |
| WR-01 | warning | open | - |
| WR-02 | warning | open | - |
| WR-03 | warning | open | - |
| WR-04 | warning | open | - |
| IN-01 | info | open | - |
| IN-02 | info | open | - |
| IN-03 | info | open | - |
| IN-04 | info | open | - |
| IN-05 | info | open | - |
| IN-06 | info | open | - |
| IN-07 | info | open | - |

Dispositions: `open` (recorded, not yet triaged), `fixed`, `skipped`, `deferred`.
Set `deferred` by hand and put the reason in the Source cell; both are preserved. A `|` in the reason is kept as prose and escaped on the next run.
Re-running the gate keeps every row it can. A row the current review no longer reports is kept and its Source cell flagged, so a finding does not leave this record silently. ONE exception: when a finding id is REUSED by a different finding, the earlier decision cannot keep a row — the id is taken — and it is dropped. A RECORDED decision (anything but `open`) is named on the console when that happens; a row still at `open` is replaced silently, because `open` records no decision to lose.
