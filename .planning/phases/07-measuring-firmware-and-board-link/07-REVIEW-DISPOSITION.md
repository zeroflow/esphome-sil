---
phase: 07
review: 07-REVIEW.md
titles: json
findings:
  - id: WR-01
    severity: warning
    disposition: open
    title: "Redaction misses resolved, peer and local addresses; `scrub()` does not scrub"
  - id: WR-02
    severity: warning
    disposition: open
    title: "Recording header limits are not checked before the run, so a bad `--board-id` or device version fails after 20 minutes"
  - id: WR-03
    severity: warning
    disposition: open
    title: "Unbounded, unauthenticated device text flows into error messages; server-hello fields feed the redactor"
  - id: WR-04
    severity: warning
    disposition: open
    title: "`ANALYZE_SECRETS=example` writes a firmware with a public key and OTA password into the flashing output directory"
  - id: WR-05
    severity: warning
    disposition: open
    title: "PCNT counts are read as `int` and widened; a 32-bit wrap makes the line unparseable"
  - id: IN-01
    severity: info
    disposition: open
    title: "`PreflightSeg` equals `MaxSeg`, so a legal 2000-segment plan collides with the preflight hold"
  - id: IN-02
    severity: info
    disposition: open
    title: "An explicit `--key` loses to a stale `SIL_BENCH_KEY`"
  - id: IN-03
    severity: info
    disposition: open
    title: "`windowRPM` is dead in production code and the test that covers it does not cover the real path"
  - id: IN-04
    severity: info
    disposition: open
    title: "Handshake failure message prints `<nil>`"
  - id: IN-05
    severity: info
    disposition: open
    title: "The host-leg known-miss tolerance accepts a swing to the other side of the truth"
open: 10
total: 10
recorded: 2026-11-15T21:31:00.896Z
---

# Phase 07: Code Review Disposition

| Finding | Severity | Disposition | Source |
|---------|----------|-------------|--------|
| WR-01 | warning | open | - |
| WR-02 | warning | open | - |
| WR-03 | warning | open | - |
| WR-04 | warning | open | - |
| WR-05 | warning | open | - |
| IN-01 | info | open | - |
| IN-02 | info | open | - |
| IN-03 | info | open | - |
| IN-04 | info | open | - |
| IN-05 | info | open | - |

Dispositions: `open` (recorded, not yet triaged), `fixed`, `skipped`, `deferred`.
Set `deferred` by hand and put the reason in the Source cell; both are preserved. A `|` in the reason is kept as prose and escaped on the next run.
Re-running the gate keeps every row it can. A row the current review no longer reports is kept and its Source cell flagged, so a finding does not leave this record silently. ONE exception: when a finding id is REUSED by a different finding, the earlier decision cannot keep a row — the id is taken — and it is dropped. A RECORDED decision (anything but `open`) is named on the console when that happens; a row still at `open` is replaced silently, because `open` records no decision to lose.
