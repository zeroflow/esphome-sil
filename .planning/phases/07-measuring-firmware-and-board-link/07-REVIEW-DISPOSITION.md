---
phase: 07
review: 07-REVIEW.md
titles: json
findings:
  - id: WR-01
    severity: warning
    disposition: fixed
    title: "`TestRecoveryBandsHostConditions` can never fail, and its skip reason is stale"
  - id: WR-02
    severity: warning
    disposition: fixed
    title: "A known miss is matched by path only, so a changed cause on `stop.duty` stays \"known\""
  - id: IN-01
    severity: info
    disposition: fixed
    title: "`meterRecovery` known-miss tests use hand-typed rows"
  - id: IN-02
    severity: info
    disposition: fixed
    title: "Stale value comment on `knownMiss.Fitted`"
  - id: IN-03
    severity: info
    disposition: open
    title: "Diagnostic file repeats the Arctic path and can panic on an empty recording"
  - id: IN-04
    severity: info
    disposition: open
    title: "`EntryDuty` assumes every recording passed the preflight"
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
  - id: IN-05
    severity: info
    disposition: open
    title: "The host-leg known-miss tolerance accepts a swing to the other side of the truth"
open: 6
total: 10
recorded: 2026-12-05T22:36:45.461Z
---

# Phase 07: Code Review Disposition

| Finding | Severity | Disposition | Source |
|---------|----------|-------------|--------|
| WR-01 | warning | fixed | 3193cfc (07.1-01: twin judged against twinKnown, no skip path) |
| WR-02 | warning | fixed | 3193cfc, 3483639 (fit.KnownMiss.WhyPrefix, fit.ClassifyRecovery in twin and host leg) |
| IN-01 | info | fixed | 3483639 (hand-typed subtest replaced; the host-leg run asserts the rows) |
| IN-02 | info | fixed | 3483639 (the type with the stale comment is gone; fit.KnownMiss.Fitted documents the recorded value) |
| IN-03 | info | open | - |
| IN-04 | info | open | - |
| WR-03 | warning | open | - (not in the current review) |
| WR-04 | warning | open | - (not in the current review) |
| WR-05 | warning | open | - (not in the current review) |
| IN-05 | info | open | - (not in the current review) |

Dispositions: `open` (recorded, not yet triaged), `fixed`, `skipped`, `deferred`.
Set `deferred` by hand and put the reason in the Source cell; both are preserved. A `|` in the reason is kept as prose and escaped on the next run.
Re-running the gate keeps every row it can. A row the current review no longer reports is kept and its Source cell flagged, so a finding does not leave this record silently. ONE exception: when a finding id is REUSED by a different finding, the earlier decision cannot keep a row — the id is taken — and it is dropped. A RECORDED decision (anything but `open`) is named on the console when that happens; a row still at `open` is replaced silently, because `open` records no decision to lose.
