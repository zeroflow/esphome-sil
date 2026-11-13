---
phase: 06
review: 06-REVIEW.md
titles: json
findings:
  - id: CR-01
    severity: critical
    disposition: fixed
    title: "Recording header line without \"k\" panics with a nil dereference"
  - id: WR-01
    severity: warning
    disposition: fixed
    title: "Output paths are not checked against the command's own inputs"
  - id: WR-02
    severity: warning
    disposition: fixed
    title: "Reader never checks that a cmd line agrees with the plan segment it names"
  - id: WR-03
    severity: warning
    disposition: fixed
    title: "start_latency is judged against the t90 repeatability"
  - id: WR-04
    severity: warning
    disposition: fixed
    title: "verify maps every Verify error to a fan-file error"
  - id: IN-01
    severity: info
    disposition: deferred
    title: "`decimate` is dead production code"
  - id: IN-02
    severity: info
    disposition: deferred
    title: "The tail-window nominal is copied three times"
  - id: IN-03
    severity: info
    disposition: deferred
    title: "A raw U+2060 character in the source"
  - id: IN-04
    severity: info
    disposition: deferred
    title: "Help text of `fan-analyze` is stale"
  - id: IN-05
    severity: info
    disposition: deferred
    title: "`Recording.Gaps` can overflow on a hostile file"
  - id: IN-06
    severity: info
    disposition: deferred
    title: "The calibration tests that guard the default tolerance are skipped by default"
  - id: IN-07
    severity: info
    disposition: deferred
    title: "`recording.Roles` is an exported mutable slice, and `fit.Run` is a very long function"
open: 0
total: 12
recorded: 2026-11-13T12:14:20.012Z
---

# Phase 06: Code Review Disposition

| Finding | Severity | Disposition | Source |
|---------|----------|-------------|--------|
| CR-01 | critical | fixed | 06-09, fix 6eee951 (RED 0ef0f3c; every kind-less spelling covered by e35bef9) |
| WR-01 | warning | fixed | 06-12, fit 3bb6a0b, simulate and report e23ded7, input_write_refused (RED fe96c03, b99352d) |
| WR-02 | warning | fixed | 06-09, fix 5b68d9f (RED 4f66f36); the optional dwell-spacing warning was not added |
| WR-03 | warning | fixed | 06-11, fix d448735 (RED 27a9606): start_latency is judged against floor_s alone |
| WR-04 | warning | fixed | 06-11, fix 89ad2f3 (RED 1dad19d): a recording with nothing to score is recording_invalid |
| IN-01 | info | deferred | out of scope of the 06-09..06-12 gap-closure pass by user decision (2026-11-13); info finding, to revisit before milestone close |
| IN-02 | info | deferred | out of scope of the 06-09..06-12 gap-closure pass by user decision (2026-11-13); info finding, to revisit before milestone close |
| IN-03 | info | deferred | out of scope of the 06-09..06-12 gap-closure pass by user decision (2026-11-13); info finding, to revisit before milestone close |
| IN-04 | info | deferred | out of scope of the 06-09..06-12 gap-closure pass by user decision (2026-11-13); info finding, to revisit before milestone close |
| IN-05 | info | deferred | out of scope of the 06-09..06-12 gap-closure pass by user decision (2026-11-13); info finding, to revisit before milestone close |
| IN-06 | info | deferred | out of scope of the 06-09..06-12 gap-closure pass by user decision (2026-11-13); info finding, to revisit before milestone close; this is verification warning W7 |
| IN-07 | info | deferred | out of scope of the 06-09..06-12 gap-closure pass by user decision (2026-11-13); info finding, to revisit before milestone close |

Dispositions: `open` (recorded, not yet triaged), `fixed`, `skipped`, `deferred`.
Set `deferred` by hand and put the reason in the Source cell; both are preserved. A `|` in the reason is kept as prose and escaped on the next run.
Re-running the gate keeps every row it can. A row the current review no longer reports is kept and its Source cell flagged, so a finding does not leave this record silently. ONE exception: when a finding id is REUSED by a different finding, the earlier decision cannot keep a row — the id is taken — and it is dropped. A RECORDED decision (anything but `open`) is named on the console when that happens; a row still at `open` is replaced silently, because `open` records no decision to lose.
