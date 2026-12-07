# Phase 8 Findings: Arctic P12 Pro PST LN calibration

The record of the Phase 8 bench, the decisions made on the maintainer's behalf, and the measured numbers. Plan 08-01
opened it before r1 with the lines below; the rest of the file is added after r3.

## Bench (gate items 1-3)

Gate 1 (bench setup): satisfied by maintainer confirmations of 2026-11-15 and 2026-12-07

- 2026-11-15: the maintainer confirmed the fan by name and SKU, on port 1, with ports 2-4 empty (07-FINDINGS.md "Fan" row; STATE.md decision 07-08).
- 2026-12-07: the maintainer said, quoted verbatim, "the bench is already running fine. Just measure."
- No checkpoint re-asks this (orchestrator ruling on the plan check, 2026-12-07).

Fan: ARCTIC P12 Pro PST LN, 5-pack ACFAN00350A, page ACFAN00343A, 450-2000 rpm, 2 PPR, 0 dB below 5 %, 3.3 V start, 0.11 A, FDB.

Board: Rev 4.0 B-sample, ESP32-C6-MINI-1-N4, `wifi-fancontroller-rev4.0b`; the fan on port 1, ports 2-4 empty. The ROADMAP's "Rev 3.3" and its plain-P12 SKU wording are stale.

Substitution (PD-01, approved 2026-12-07): Measured fan: ARCTIC P12 Pro PST LN (ACFAN00350A / ACFAN00343A), the bench fan; it replaces the plain Arctic P12 PWM PST in the library as `arctic-p12-pro-pst-ln` (PD-01, 08-FINDINGS.md).

Approval (PD-01): maintainer delegation of 2026-12-07, quoted: "You decide. I don't care enough. Assume most. And the bench is already running fine. Just measure."

The delegation answered a planning question that listed the bench SKU among the open decisions; the orchestrator ruling on the plan check (2026-12-07, iteration 2) holds it as the maintainer's approval of PD-01. It is recorded before r1, and the 08-05 review confirms it but does not introduce it.

PD-01 decision: the measured fan gets its own library file `fans/arctic-p12-pro-pst-ln.toml` (id `arctic-p12-pro-pst-ln`, name "ARCTIC P12 Pro PST LN", sources from the ACFAN00343A page) and becomes `fanlib.DefaultFan`. In the same reviewed commit the plain-P12 file `fans/arctic-p12-pwm-pst.toml` leaves the library; a byte-identical copy lives on as the synthetic regression truth `testdata/fans-synthetic/arctic-p12-pwm-pst.toml`, pinned by sha256 `e33c9afc7c6424afd0af5d5382187f5ff36ff35f13fa11f2e758c34024ed10a5`. Rejected: rewriting the plain-P12 file in place with the Pro's numbers (its id and name would then describe a different product, ACFAN00120A). Rejected: keeping the plain P12 in the library (A1's assumed constants would still ship).

Decision (2026-12-07, criterion 3): "Measure, 8.1 on fail" (maintainer, binding).

Phase 8 keeps its scope: measure, fit, pre-register the tolerance, judge the hold-out once, with no in-phase model iteration. Criterion 3 is met in Phase 8 only on a PASS of the hold-out; otherwise CAL-02 stays open and criterion 3 moves with F-04 to decimal phase 8.1, while CAL-01 and A1 still close. The phase may then close with CAL-02 open, and its verification reports criterion 3 as not met in Phase 8 and routed to 8.1.

Bench idle (accepted 2026-12-07): between runs the fan is held at 0 % by an in-repo holder (fan-analyze run on a 0 % rest plan); if the holder cannot start, the fan stays at the fail-safe 100 % and that is recorded.

The pending todo `2026-12-06-meter-firmware-idle-at-0-percent.md` records that the maintainer wants the bench quiet outside measurements, and the maintainer guidance of 2026-12-07 on the plan check holds the quiet idle as the intended, accepted state. The firmware's own idle stays 100 % (P-11, PD-09).
