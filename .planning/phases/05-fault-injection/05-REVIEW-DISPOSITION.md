---
phase: 05
review: 05-REVIEW.md
titles: json
findings:
  - id: WR-01
    severity: warning
    disposition: fixed
    title: "Fault flags that have left the 60 s window are drawn pinned to the left edge"
  - id: WR-02
    severity: warning
    disposition: fixed
    title: "Clear endpoint treats `null`, `{}` and trailing garbage as \"clear every port\""
  - id: IN-01
    severity: info
    disposition: open
    title: "Stale phase-plan comments contradict the code"
  - id: IN-02
    severity: info
    disposition: open
    title: "Fault history is not served while the sample ring is empty"
  - id: IN-03
    severity: info
    disposition: open
    title: "Plot marks stay hidden if the connection drops during the history join"
  - id: IN-04
    severity: info
    disposition: open
    title: "Test-only helpers are exported from production page modules"
  - id: IN-05
    severity: info
    disposition: open
    title: "Selector built from catalog strings"
open: 5
total: 7
recorded: 2026-11-12T19:40:43.033Z
---

# Phase 05: Code Review Disposition

| Finding | Severity | Disposition | Source |
|---------|----------|-------------|--------|
| WR-01 | warning | fixed | 05-REVIEW-FIX.md |
| WR-02 | warning | fixed | 05-REVIEW-FIX.md |
| IN-01 | info | open | - |
| IN-02 | info | open | - |
| IN-03 | info | open | - |
| IN-04 | info | open | - |
| IN-05 | info | open | - |

Dispositions: `open` (recorded, not yet triaged), `fixed`, `skipped`, `deferred`.
Set `deferred` by hand and put the reason in the Source cell; both are preserved. A `|` in the reason is kept as prose and escaped on the next run.
Re-running the gate keeps every row it can. A row the current review no longer reports is kept and its Source cell flagged, so a finding does not leave this record silently. ONE exception: when a finding id is REUSED by a different finding, the earlier decision cannot keep a row — the id is taken — and it is dropped. A RECORDED decision (anything but `open`) is named on the console when that happens; a row still at `open` is replaced silently, because `open` records no decision to lose.
