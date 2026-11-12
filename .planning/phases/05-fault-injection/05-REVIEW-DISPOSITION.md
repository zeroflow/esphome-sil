---
phase: 05-fault-injection
review: 05-REVIEW.md
review_status: issues_found
recorded: 2026-11-12
counts:
  open: 7
  fixed: 0
  accepted: 0
  deferred: 0
  total: 7
---

# Phase 05 — Code Review Disposition

One row per finding in `05-REVIEW.md`. Every row starts `open`; change it to `fixed` (with the commit), `accepted` (with why) or `deferred` (with where it is tracked).

| ID | Severity | Finding | Disposition | Note |
|----|----------|---------|-------------|------|
| WR-01 | warning | Fault flags 60–62 s old drawn pinned to the plot's left edge (`ui/web/js/plot.js`) | open | |
| WR-02 | warning | `fault.clear` accepts `null`, `{}` and trailing junk as "clear every port" (`internal/control/operations.go`) | open | |
| IN-01 | info | Stale "plan 05-0x" comments say behaviour is still to come | open | |
| IN-02 | info | Fault history empty while the sample ring is empty (~first 100 ms of an engine) | open | |
| IN-03 | info | Plot marks stay hidden if the socket drops during the history join | open | |
| IN-04 | info | Test-only helpers exported from production page modules | open | |
| IN-05 | info | CSS selectors built from unescaped catalog kind strings | open | |
