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

Gate 1, setup (addition): the measuring firmware was already flashed and is not touched in this phase (P-11); the runs report `fw=c6-2026.10.1`.

Gate 2 (preflight, 08-01): pass, port 1 1960.0 rpm in [1400, 2600], ports 2-4 counted 0

The probe (14 s plan `gate2-preflight`, run before r1 with the holder off and no other API client; exit 0), its `preflight` object verbatim:

```json
{"band": [1400, 2600], "others": {"2": 0, "3": 0, "4": 0}, "port": 1, "rpm": 1960.0002235092688, "settle_s": 5, "settled": true}
```

The same reading in the preflight of each campaign run:

| Run | `preflight` object |
|-----|--------------------|
| r1 | `{"band": [1400, 2600], "others": {"2": 0, "3": 0, "4": 0}, "port": 1, "rpm": 1970.0016321224393, "settle_s": 4, "settled": true}` |
| r2 | `{"band": [1400, 2600], "others": {"2": 0, "3": 0, "4": 0}, "port": 1, "rpm": 1961.7694705666509, "settle_s": 10, "settled": true}` |
| r3 | `{"band": [1400, 2600], "others": {"2": 0, "3": 0, "4": 0}, "port": 1, "rpm": 2000.0002257170854, "settle_s": 2, "settled": true}` |

Gate 3 (device-side runs, 08-01): plan cal-default (102 segments, 1385 s), every run exit 0, no retry recorded, no `.invalid` file left in `reports/08`.

| Run | Exit | Samples | Holes | Size | sha256 (committed fixture) |
|-----|------|---------|-------|------|----------------------------|
| r1 | 0 | 27700 | 0 | 1,507,193 B | `d6f5f50d7c7cee1dd6666a92cedad36638daeb00e9629fe8fac1a3bc29da44b4` |
| r2 | 0 | 27700 | 0 | 1,507,193 B | `f6a2b30d622f5725087c1bebdd5d665159e67a1cd19b4de134ecee9bf288e8f7` |
| r3 | 0 | 27700 | 0 | 1,507,193 B | `6036e8c0fa7c86b3066a32b92589c962f7e7d7b8fa4b11b4c9189faec574f23d` |

The stock-tach cross-check of the three runs is within 1 % (r1 -0.59 %, r2 -0.92 %, r3 +0.92 %). The hold-out is recorded in 08-05.

Gate 4: the maintainer review of the report is the planned checkpoint of 08-05 Task 3.

Frozen binary: `reports/08/sil`, built at commit `55caaa3bebc51686f431ae340e27176c7d317904` (`reports/08/sil.commit`); the gate 2 probe, r1, r2, r3, the fit, the verdicts, the report and the holder all ran it.

Holder events (`reports/08/holder-events.txt`, verbatim):

```
Holder (08-01, task 1): on (after r1; stopped at the PD-02 kind-chain check, step 7)
Holder (08-01, task 2): off (before r2)
Holder (08-01, task 2): on (after r3)
```

## Decisions (planner, delegated 2026-12-07)

The maintainer skipped discuss-phase on 2026-12-07 ("You decide. I don't care enough. Assume most. And the bench is already running fine. Just measure."). Each open decision is made here with its reason, so it can be reviewed. This register is copied from 08-01-PLAN.md; amendments are in `## Decision amendments` below.

The ROADMAP gate maps onto this phase as follows (orchestrator ruling on the plan check, 2026-12-07, binding):
- **(1) bench setup:** already answered by the maintainer and recorded, not asked again. The fan facts (ARCTIC P12 Pro PST LN, 5-pack ACFAN00350A, single-fan page ACFAN00343A, on port 1) were confirmed on 2026-11-15, and on 2026-12-07 the maintainer said "the bench is already running fine. Just measure." Task 1 step (5a) cites both in 08-FINDINGS.md, before r1.
- **(2) preflight:** an automated, blocking probe in Task 1 (planning note "Gate 2"). It stops the plan before r1 only on a mismatch, and that stop is the human escalation path.
- **(3) device-side runs:** r1, r2 and r3 here, and the hold-out in 08-05.
- **(4) maintainer review of the report:** the one planned human checkpoint of the phase, 08-05 Task 3.

- **PD-01, which fan, and what "replaced" means.** The measured fan gets its own library file `fans/arctic-p12-pro-pst-ln.toml` (id `arctic-p12-pro-pst-ln`, name "ARCTIC P12 Pro PST LN", sources from the ACFAN00343A page), and it becomes `fanlib.DefaultFan`. In the same reviewed commit, the plain-P12 file `fans/arctic-p12-pwm-pst.toml` leaves the library. A byte-identical copy of it lives on as the synthetic regression truth `testdata/fans-synthetic/arctic-p12-pwm-pst.toml`, pinned by sha256 `e33c9afc7c6424afd0af5d5382187f5ff36ff35f13fa11f2e758c34024ed10a5`.
  - Criterion 2's "`fans/arctic-p12-pwm-pst.toml` is replaced by the measured schema 2 file" is met this way: the assumed Arctic leaves `fans/`, and the measured Arctic enters `fans/` as the default, in one reviewed change.
  - Rejected: rewriting the plain-P12 file in place with the Pro's numbers. The id and name would then describe a different product (ACFAN00120A). F-03 asks for an own file and datasheet block. The synthetic tests would churn either way.
  - Rejected: keeping the plain P12 in the library. A1's assumed constants would still ship.
  - **The substitution sentence (SUB), defined here and never reworded:** "Measured fan: ARCTIC P12 Pro PST LN (ACFAN00350A / ACFAN00343A), the bench fan; it replaces the plain Arctic P12 PWM PST in the library as `arctic-p12-pro-pst-ln` (PD-01, 08-FINDINGS.md)."
  - **Approved before the measurement is spent.** On 2026-12-07 the maintainer answered a planning question that listed the bench SKU among the open decisions with "You decide. I don't care enough. Assume most. And the bench is already running fine. Just measure." The orchestrator ruling on the plan check (2026-12-07, iteration 2, binding) holds that delegation as the maintainer's approval of PD-01.
    - Task 1 step (5a) records SUB, this decision and the approval in 08-FINDINGS.md `## Bench (gate items 1-3)`, and commits them before r1 starts.
    - No checkpoint is added for it.
  - CAL-01 is closed honestly: 08-07 copies SUB verbatim from that line into REQUIREMENTS (the CAL-01 amendment), ROADMAP and STATE. The 08-05 review shows the recorded line again for confirmation; it does not introduce it.
  - Reversibility: costly, flagged only and not gated. A user-visible default and id change; a revert restores both.
- **PD-02, the campaign base (F-03). Amended 2026-12-07 (see `## Decision amendments`): `stop.duty` is `measured` in the fit; `start.duty` is the only `unobservable` threshold.** `analyze/calibration/arctic-p12-pro-pst-ln/base.toml` is an input, not a library file. Its values:
  - `tach.ppr` 2 (datasheet: 2 pulses per revolution).
  - Curve end points 450 rpm (datasheet minimum) and 2000 rpm at 100 % (datasheet maximum).
  - `[datasheet]` ref_rpm 2000, power_w 1.32 (0.11 A at 12 V, both datasheet), and airflow_m3h from the ARCTIC ACFAN00343A page. If no airflow figure can be read from an ARCTIC page of this fan, there is no `[datasheet]` table and a finding records the gap.
  - `stop.duty` 0.075 and `start.duty` 0.085, provenance `"stop.duty" = "unobservable:ramp_bracket"` and `"start.duty" = "unobservable:ramp_bracket"`. These are the midpoints of the brackets that the real ramp of `testdata/real/arctic-p12-rest60-r1.ndjson` shows: stopped at 0.0699 and turning at 0.0801 going down, stopped at 0.0801 and turning at 0.0899 going up (07.1 F-02).
  - **One kind through the chain: `unobservable`.** The fit cannot observe the two thresholds (F-02). `fit` writes every path it cannot pin as `unobservable` with no source and keeps the base's number (fit.go `assemble` and `standIn`); it never copies the base's kind for these two paths. So the base declares them `unobservable` already, with the ramp bracket as the source of the stand-in. fit-r1.toml then holds `"stop.duty" = "unobservable"` and `"start.duty" = "unobservable"`, and the promoted file inherits both lines unchanged, because the 08-05 preview changes only comments and measured.tolerance. `assumed` is used for neither threshold anywhere in the chain. `sil fans` shows them as `unobservable`, which is what criterion 2 asks for an unobservable value.
  - Every other value is the `fit.Template` prior, provenance `assumed`; the fit replaces what it can observe (as `measured`) or marks it `unobservable`.
  - Reason: real data leads (memory: the bench is plentiful; real data over synthetic). The datasheet's "stops below 5 %" is not where this fan stops on this board (F-03), so it is kept as a source note only. The fit cannot observe the thresholds (F-02, hysteresis below the 0.03 probe step), so the base's numbers are what the fitted file carries as `unobservable` stand-ins. The best stand-in is the value the real ramp brackets, committed before any verdict.
- **PD-03, the campaign plans (F-08).** `plan-default.toml` (name `cal-default`) is `measure.DefaultPlan`, and `plan-holdout.toml` (name `cal-holdout`) is `measure.HoldoutPlan`. In both, every segment with role `step` or `repeat` has a dwell of 25 s; everything else is identical.
  - Reason: F-08 found that 15 s is marginal for this fan, with the tail still rising after big steps; at least 25 s is needed.
  - The built-in plans stay unchanged, so no synthetic pin or golden moves. TestCalibrationPlansDeriveFromBuiltins pins the derivation.
- **PD-04, the t90 step rule and threshold margin (F-06).**
  - `t90.min_step_rpm` = 10 x ceil(30 x max r_rms / 10), where r_rms is the repeat-block repeatability of r1..r3. The last 10 % of a scored step must be at least 3 noise standard deviations, so 0.1 x step >= 3 x r_rms. The expected value is about 330 rpm, so every campaign step is scored.
  - A step the replay moves by less than min_step_rpm is listed as skipped (`under t90.min_step_rpm`), as it has been since 07-14; F-06's second half needs no new code.
  - `steady.threshold_margin` = 0.03, the probe step of `fit.Identify`.
- **PD-05, the pre-registered tolerance rule (F-09).** It is computed by `sil fan-analyze repeat` (08-04) on r1, r2, r3 only. The fit-r1 fan is used for the tach and the threshold classification. `compare.Between` scores every ordered pair (ref, other) of the three recordings through the verify scorer. Per family:
  - floor = max(resolution, 2 x the largest Between value).
  - k = ceil to 0.5 of (2 x the largest Value/Repeatability) where Repeatability > 0, else 0.
  - k is 0 for start_latency, start/stop duty and steady_bias (no repeatability exists for them; start_latency.k must be 0 by LoadTolerance).
  - Relative floors are 0, except steady_bias.floor_rel, whose unit is relative.
  - Resolutions:
    - steady and near steady: 6 rpm (one count in the 5 s tail at 2 PPR).
    - rms_windowed and duty rms: 30 rpm (one count in a 1 s window).
    - t90: 0.5 s (the window stride).
    - start_latency: 0.05 s (one sample period).
    - start/stop duty: 0.01 (one ramp step).
    - steady_bias: 0.005.
  - Rounding is always up: rpm to 1, seconds to 0.01, fractions to 0.001, k to 0.5.
  - `provisional = false`.
  - The file is committed BEFORE the hold-out is recorded (08-05), and a test re-derives it from the committed fixtures.
  - The factor 2 is stated in advance: a model is not expected to match a run better than a second run of the same fan does, and it gets 2x headroom because the hold-out is a different plan on a different day.
- **PD-06, fit and verdict procedure.** The fit is made on r1 alone, chosen now, before r2, r3 or the hold-out exist. The hold-out (plan cal-holdout) is recorded once, after the tolerance commit. `verify` and `report` use `--tolerance` of the committed file.
  - Expected honest outcome: rms_windowed and the duty rms metrics may fail on model form (F-04: 07.1 measured a real rms_windowed about 83-92 rpm, mostly model form). Whatever the verdict, it is recorded and never tuned away.
  - A failing hold-out is spent. The orchestrator routes F-04 to a decimal phase 8.1 (`/gsd-phase --insert`, the ROADMAP's budget of one more decimal phase). 8.1 needs a new hold-out against the same frozen tolerance.
  - **Maintainer decision, 2026-12-07, binding: "Measure, 8.1 on fail".** It answers the plan checker's blocker on criterion 3. Phase 8 keeps its scope: measure, fit, pre-register the tolerance, judge the hold-out once. No in-phase model iteration. It re-scopes how criterion 3 may be met: in Phase 8 on a PASS of the hold-out, otherwise in decimal phase 8.1. On a FAIL, CAL-02 stays open and F-04 goes to 8.1, while CAL-01 and A1 still close, and the phase may close with CAL-02 open; the phase verification reports criterion 3 as not met in Phase 8 and routed to 8.1. Recorded before r1 in 08-FINDINGS.md (Task 1 step 5a, the line `Decision (2026-12-07, criterion 3): "Measure, 8.1 on fail" ...`) and in the ROADMAP Phase 8 section (written at planning); 08-05 Task 1 checks that both are in the tree of the pre-registration commit, so both precede the hold-out.
  - Promotion is the planner's recommendation in either outcome: CAL-01 completes (measured beats assumed), and CAL-02 completes only on PASS.
  - **On FAIL, accepting the report does not imply promotion.** 08-05 Task 3 then asks a second, explicit question and records its answer on a line of its own: `Promotion on fail (08-05): promote` or `Promotion on fail (08-05): hold: <reason>`. 08-06 promotes a failing fit only with `promote`. On `hold`, 08-06 and 08-07 do not run, the library stays unchanged, CAL-01 stays open, and the orchestrator routes F-04 to 8.1. On PASS, no such line is written.
  - The promoted file differs from fit-r1.toml only in comments, the `measured.tolerance` string and its provenance line.
- **PD-07, carried items.**
  - Host-leg `tach.noise_rpm` and the two host t90 truth misses: the host leg is run once on the final code (08-07). That run is needed anyway, because its truth file moves to testdata/fans-synthetic. A cleared miss is removed from knownRecoveryMisses. Anything else stays carried by name and kind, owned by the next milestone. DefaultTolerance, bands and seeds are unchanged (P-09). F-09 pre-registration applies to the real fan only.
  - Noctua seed 21: context only.
  - F-04: dispositioned by the verdict's attribution (08-05).
- **PD-08, fixtures.** All four campaign recordings (r1, r2, r3 and the hold-out) are committed byte-identical to `testdata/real/`, about 1.3 MB each. The tolerance pin test and the promoted file's `recording_sha256` must trace to committed bytes (invariant test, 08-06).
- **PD-09, out of scope.**
  - The pending todo "meter firmware idle at 0 %" does not ride along. It needs a MEAS-02/D-18 amendment, a reflash and golden changes, and it does not affect measurement.
  - rec_schema 2 optional header fields stay deferred (owner v0.3 with CAL-03). A format change mid-campaign would split the campaign's recordings; provenance lives in testdata/real/README.md and `[measured]`.
- **PD-10, bench outputs.** Recordings, fit JSON, verdicts and report.html are written to `reports/08/`, which is gitignored (the 07 and 07.1 convention). Only the fixtures, the fit, the tolerance and the inputs are committed. The maintainer reviews `reports/08/report-holdout.html`.

## Assumption delta (decision record)
Detector signal: `chosen` on "a single fan on the chosen port" (ROADMAP Gate). This is not a derived-to-chosen modelling change. The port is the existing `--port` flag of `sil fan-analyze run`, and the gate only asks that one fan is on it. Verdict: no-change for that signal.
The real generalization this phase makes is a pluralization the detector did not name: "the Arctic P12" becomes two fans, the plain P12 (synthetic regression truth) and the P12 Pro PST LN (measured library default).
Primary noun: the fan id of the measured bench fan (`arctic-p12-pro-pst-ln`), with its own SKU and sources.
Decision: promote. The measured fan becomes the library default. The plain P12 is demoted to a test fixture outside the library (testdata/fans-synthetic), not kept alongside in fans/.
Invariant test (accepted, plan 08-06 Task 2): TestShippedMeasuredFansTraceToFixtures. Every shipped fan with a [measured] table names a recording_sha256 equal to a committed testdata/real fixture, and a tolerance whose file and sha256 exist in the repository. The default fan is a measured fan.


## Decision amendments

PD-02 amendment (maintainer, 2026-12-07, via the orchestrator checkpoint at 08-01 Task 1 step 7): `stop.duty` is `measured` in `fit-r1.toml`; the fit's own kind is kept. `start.duty` stays the only `unobservable` threshold.

Reason: on r1 (plan cal-default, 25 s dwells) the fit pinned `stop.duty` at 0.08 (kind `measured`; the base's 0.075 stand-in, `unobservable:ramp_bracket`, is overridden by the fit), while `start.duty` stayed 0.085, `unobservable`, bounded from one side only (moving it to 0.075 or 0.115 changes the objective by -63.7 and 6.06e+03 noise variances, below 20 on a side). The original PD-02 expected both thresholds to be unobservable (07.1 F-02); the longer dwells of PD-03 make the stop threshold observable. The maintainer chose to relabel rather than force the fit's kind back to `unobservable`, and no r1 is re-recorded. `base.toml` stays as committed.

Consequences: `base.toml` declares both thresholds `unobservable:ramp_bracket` as committed; `fit-r1.toml` holds `"stop.duty" = "measured"` and `"start.duty" = "unobservable"`; TestCalibrationFitR1 pins exactly that. The downstream rule "the promoted file inherits both threshold lines unchanged" (08-05 preview, 08-06) becomes: the promoted file inherits the `start.duty` unobservable line unchanged and `stop.duty` as `measured` from the fit. Plan 08-05 and 08-06 read this amendment, not the PD-02 bullet of the plan.

## Findings

none yet

The datasheet airflow was read from the ACFAN00343A page (83 m3/h), so the base has its `[datasheet]` table and there is no F-08-01.

## Repeatability pass (08-01)

Repeat-block repeatability from `verify` of fit-r1 on each recording (rpm; t90 in s):

| Recording | steady | rms | t90 | pairs | source |
|-----------|--------|-----|-----|-------|--------|
| r1 | 1.228 | 10.12 | 0.235 | 3 | repeat_block |
| r2 | 3.240 | 9.605 | 0.372 | 3 | repeat_block |
| r3 | 1.142 | 9.660 | 0.183 | 3 | repeat_block |

These agree with what 07.1 led to expect (rms about 10-11, steady about 2.4, t90 about 0.2). They are inputs of the tolerance rule (PD-05, 08-04), not a tolerance.

Fit of r1 with the committed base (`fit-r1.toml`, kind per value), after the PD-02 amendment:

| Path | Kind | Value |
|------|------|-------|
| stop.duty | measured | 0.08 |
| start.duty | unobservable | 0.085 (base stand-in; one-sided bound) |
| start.delay_s | measured | 0.023 |
| dynamics.tau_up_s / tau_down_s | measured | 4.892 / 4.952 |
| dynamics.coast_tau_s | measured | 0.259 |
| curve.up / curve.down | measured | 12 points each, up flat at 589 rpm for duty 0.09-0.2 |
| tach.noise_rpm | measured | 4.9 |
| tach.ppr | assumed | 2 |
| datasheet.* | datasheet:arctic_page | 83 m3/h, 1.32 W, ref 2000 rpm |
| measured.tolerance | assumed | `unverified` until 08-05 |

Unobservable: `start.duty`, "the recording bounds start.duty from one side only: moving it to 0.075 or 0.115 changes the fit objective by -63.7 and 6.06e+03 noise variances (< 20 on a side)". The fit raised no warnings.

Observations for the 08-05 review (not findings, no verdict): several fitted values are far from the `fit.Template` priors and from 07.1's numbers: tau_up and tau_down about 4.9 s (priors 1.0 and 2.5), coast_tau 0.259 s (prior 5.0), start delay 0.023 s (prior 0.3), tach.noise_rpm 4.9 against the 12.4-12.8 rpm 07.1 measured at 15 s dwells, and a flat 589 rpm up curve between duty 0.09 and 0.2. They are recorded as fitted and not edited.

In-sample verdict of fit-r1 against the provisional DefaultTolerance: FAIL, 3 of 35 metrics (information, not the verdict of CAL-02 (in-sample, provisional tolerance)):

| Metric | Value | Limit |
|--------|-------|-------|
| steady_up_0.15 | 66 rpm | 60 |
| start_duty_rms | 82.22 rpm | 40 |
| rms_windowed | 55.92 rpm | 32 |

The same three metrics fail on r2 (66, 82.98, 56.63) and r3 (66, 83.32, 56.70) in the same way,, although the fit never saw r2 and r3. That is not a hold-out verdict either: it is the same plan on the same day. Two t90 steps are skipped on r1 (`t90_step3_0.7_0.4` 485 rpm and `t90_step8_0.6_0.3` 460 rpm, under the provisional `t90.min_step_rpm` 500); PD-04 sets that bound from the repeatability above.

## Tolerance (pre-registered, 08-05)

The rule is PD-05 (`compare.CalibrationRule`, plan 08-04): per family, floor = max(resolution, 2 x the largest `compare.Between` value over every ordered pair of r1, r2, r3), k = 2 x the largest value/repeatability rounded up to 0.5, k 0 for start_latency, duty and steady_bias, `t90.min_step_rpm` = 10 x ceil(30 x max r_rms / 10), `steady.threshold_margin` 0.03. It was applied mechanically by `sil fan-analyze repeat` (frozen binary `reports/08/sil-0805`, built at commit `3cf9b5d7577b0f3919398e3975adce8703e9a77e`); the written file was not edited. This tolerance is planner-derived under PD-05 from the real repeatability pass; it is not DefaultTolerance, which stays the provisional synthetic default (P-09).

Inputs, by sha256:

| Input | sha256 |
|-------|--------|
| `fit-r1.toml` (tach and threshold classification) | `8047b773225dcdbca91e79f77f0b9a37dc24d8a11d1eead06fc13930bed8f08a` |
| r1 `testdata/real/arctic-p12-pro-cal-default-r1.ndjson` | `d6f5f50d7c7cee1dd6666a92cedad36638daeb00e9629fe8fac1a3bc29da44b4` |
| r2 `testdata/real/arctic-p12-pro-cal-default-r2.ndjson` | `f6a2b30d622f5725087c1bebdd5d665159e67a1cd19b4de134ecee9bf288e8f7` |
| r3 `testdata/real/arctic-p12-pro-cal-default-r3.ndjson` | `6036e8c0fa7c86b3066a32b92589c962f7e7d7b8fa4b11b4c9189faec574f23d` |

Output: `analyze/calibration/arctic-p12-pro-pst-ln/tolerance.toml`, sha256 `403c2868ba3385a76ad737c72fc09d4577349ff7a8dacb0662bc0a18a488d8e9`, `provisional = false`. `TestCalibrationTolerancePinned` re-derives it byte for byte in `make check`.

Derived values per family, beside the project default. The default columns are read from `compare.DefaultTolerance` (internal/analyze/compare/compare.go); relative floors are named where the default has one, the derived file has none except steady_bias.

| Family | Unit | Resolution | Max Between value | Max ratio | Derived floor | Derived k | DefaultTolerance floor | DefaultTolerance k |
|--------|------|-----------|-------------------|-----------|---------------|-----------|------------------------|--------------------|
| steady | rpm | 6 | 6.0016 (114 metrics) | 5.257 | 13 | 11 | 60 (+3 % rel) | 3 |
| near steady | rpm | 6 | 6.0001 (12) | 5.256 | 13 | 11 | 70 (+10 % rel) | 3 |
| steady_bias | fraction | 0.005 | 0.001922 (12) | 0 | 0.005 | 0 | 0.03 (rel) | 0 |
| t90 | s | 0.5 | 1.6 (48) | 8.764 | 3.2 | 18 | 2.5 (+35 % rel) | 3 |
| start_latency | s | 0.05 | 0.1000 (6) | 0 | 0.21 | 0 | 0.5 | 0 |
| duty (start/stop) | duty | 0.01 | 0 (12) | 0 | 0.01 | 0 | 0.02 | 0 |
| duty rms | rpm | 30 | 14.36 (12) | 1.495 | 30 | 3 | 40 | 0 |
| rms_windowed | rpm | 30 | 15.57 (6) | 1.621 | 32 | 3.5 | 32 | 1.5 |

- `t90.min_step_rpm` 310, from the largest repeat-block r_rms 10.1215 rpm (r1; r2 9.6051, r3 9.6597). The default is 500.
- `steady.threshold_margin` 0.03 (same as the default).
- `provisional = false`.
- Limits that follow on r1's repeatability (rms 10.12 rpm, steady 1.228 rpm, t90 0.2345 s): steady 13.51 rpm, rms_windowed 35.43 rpm, start_duty_rms 30.36 rpm, t90 max(3.2, 18 x 0.2345) = 4.22 s.

In-sample verdict against this tolerance (`reports/08/verify-r1-registered.json`; labelled in-sample, `holdout: false`, information only, not the verdict of CAL-02): FAIL, 19 of 37 metrics, no metric skipped. Failing: `steady_down_0.9`, `steady_down_0.8`, `steady_down_0.7`, `steady_down_0.6`, `steady_down_0.5`, `steady_down_0.4`, `steady_up_0.1`, `steady_up_0.15` (66 rpm), `steady_up_0.3`, `steady_up_0.4`, `steady_up_0.5`, `steady_up_0.6`, `steady_up_0.7`, `steady_up_0.8`, `steady_up_0.9`, `steady_up_1`, `steady_bias_down` (0.00886 against 0.005), `start_duty_rms` (82.22 against 30.36) and `rms_windowed` (55.92 against 35.43). Against the provisional default the same recording fails 3 of 35 (see above; the two t90 steps that `min_step_rpm` 500 skipped are scored at 310, hence 37 metrics here): the derived steady floor of 13 rpm (limit 13.51) is far tighter than the default's 60 rpm, and the fit's in-sample steady residuals are 13.75 to 21 rpm over most of the sweep. That is recorded as measured; the tolerance is not touched (P-04).

Committed before the hold-out recording exists (F-09).

## Verdict (08-05)

Pre-registration commit: `b528e100fb52eea4d0578fbf4b215ef14f3ec9df` (`feat(08-05): pre-registered tolerance of the P12 Pro from the repeatability pass (PD-05, F-09)`), commit time 2026-12-07T18:23:17Z, an ancestor of the commit that adds the hold-out fixture. Hold-out run started 2026-12-07T18:23:25Z (`reports/08/holdout.started`), eight seconds after it, and the run finished with exit 0 (1320 s, 97 segments, 26400 samples, 0 holes, gaps 0; preflight port 1 settled at 1984.8 rpm in band [1400, 2600], ports 2-4 at 0; stock-tach cross-check -0.64 %). No retry was needed; no `.invalid` file exists.

Hold-out recording `testdata/real/arctic-p12-pro-cal-holdout-r1.ndjson`, sha256 `6eda0941095ee68dd042a915a3dbe60d01c64e8584f1eca786ff83fc7b2adce7`, plan `cal-holdout`. Judged once: `sil fan-analyze verify fit-r1.toml <hold-out> --tolerance tolerance.toml` with the frozen binary `reports/08/sil-0805` (commit `3cf9b5d7577b0f3919398e3975adce8703e9a77e`), exit 1. Verdict: `holdout: true`, `tolerance.provisional: false`, tolerance sha256 `403c2868ba3385a76ad737c72fc09d4577349ff7a8dacb0662bc0a18a488d8e9`, fit `fit-r1.toml` (recording_sha256 of r1, `d6f5f50d...`, which differs from the hold-out's). 36 metrics, 17 failing, 1 skipped. `TestCalibrationHoldoutVerdict` pins exactly this outcome.

Repeat-block repeatability of the hold-out itself (from its own repeat block): steady 1.238 rpm, rms 7.360 rpm, t90 0.3028 s, 3 pairs. The registered limits are max(floor, k x repeatability): steady 13.62 rpm, t90 5.45 s, start_duty_rms and stop_duty_rms 30 rpm, rms_windowed 32 rpm (k x repeatability 25.76 rpm is below the floor).

| Metric | Value | Limit | Floor | k | Repeatability | Pass |
|--------|-------|-------|-------|---|---------------|------|
| `steady_down_0.85` | 18 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_down_0.75` | 19.47 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_down_0.65` | 21.04 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_down_0.55` | 24 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_down_0.45` | 16.49 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_down_0.35` | 16.46 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_down_0.25` | 1.458 rpm | 13.62 | 13 | 11 | 1.238 | pass |
| `steady_down_0.18` | 6.548e-11 rpm | 13.62 | 13 | 11 | 1.238 | pass |
| `steady_down_0.12` | 1.419e-10 rpm | 13.62 | 13 | 11 | 1.238 | pass |
| `steady_up_0.12` | 42 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_up_0.18` | 17.99 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_up_0.25` | 6 rpm | 13.62 | 13 | 11 | 1.238 | pass |
| `steady_up_0.35` | 19.56 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_up_0.45` | 18 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_up_0.55` | 18 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_up_0.65` | 10.47 rpm | 13.62 | 13 | 11 | 1.238 | pass |
| `steady_up_0.75` | 15 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_up_0.85` | 19.53 rpm | 13.62 | 13 | 11 | 1.238 | **FAIL** |
| `steady_up_0.95` | 4.509 rpm | 13.62 | 13 | 11 | 1.238 | pass |
| `t90_step1_0.95_0.45` | 2.3 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `t90_step2_0.45_0.8` | 0.5 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `t90_step3_0.8_0.22` | 1.3 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `t90_step4_0.22_0.6` | 2.5 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `t90_step5_0.6_1` | 1.5 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `t90_step6_1_0.35` | 2.5 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `t90_step7_0.35_0.7` | 0.1 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `t90_step8_0.7_0.15` | 0.3 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `t90_step9_0.15_0.5` | 3.8 s | 5.45 | 3.2 | 18 | 0.3028 | pass |
| `start_latency` | 0.2 s | 0.21 | 0.21 | 0 | 0 | pass |
| `steady_bias_up` | 0.01405 fraction | 0.005 | 0.005 | 0 | 0.001105 | **FAIL** |
| `steady_bias_down` | 0.009951 fraction | 0.005 | 0.005 | 0 | 0.001154 | **FAIL** |
| `start_duty` | 0 duty | 0.01 | 0.01 | 0 | 0 | pass |
| `stop_duty` | 0 duty | 0.01 | 0.01 | 0 | 0 | pass |
| `start_duty_rms` | 87.64 rpm | 30 | 30 | 3 | 7.36 | **FAIL** |
| `stop_duty_rms` | 14.11 rpm | 30 | 30 | 3 | 7.36 | pass |
| `rms_windowed` | 60.54 rpm | 32 | 32 | 3.5 | 7.36 | **FAIL** |

Skipped (1): `t90_step10_0.5_0.3`, "the replay moves 293 rpm, under t90.min_step_rpm 310".

### Attribution of every failing metric

Every failing metric is classified F-04 (model form: rate-limited acceleration, start kick, first-pulse latency, flat low end of `curve.up`), F-02 (thresholds the fit cannot observe) or new. The classification is a reading of the measured traces and of the sign pattern of the residuals, not a model experiment: no model iteration happens in this phase (maintainer decision 2026-12-07). Numbers below come from the hold-out and from the in-sample recording r1 (`reports/08/sweep-holdout.txt`, `sweep-r1.txt`, `attrib-holdout.json`, `attrib-r1.json`), computed with the scorer's own windows and replay by a throwaway test that was not committed; it reproduces the verdict's `rms_windowed` exactly (60.537 hold-out, 55.920 in-sample).

- **`steady_down_0.85`, `0.75`, `0.65`, `0.55`, `0.45`, `0.35`** (16.5 to 24.0 rpm against 13.62): F-04. Signed residual (measured minus model) is -18.0, -19.5, -21.0, -24.0, -16.5, -16.5 rpm: the model's 5 s tail sits above the measured one at every failing point. The in-sample sweep shows the same sign and size at the fit's own knots (-13.1 to -16.1 rpm for duty 0.3 to 0.9), so this is not a day-to-day shift. It is consistent with the single first-order lag (tau 4.9 s fitted) not having settled in a 15 s sweep dwell, while the real fan has (about 170 rpm step x exp(-12.5 s / 4.9 s) = 13 rpm). Rate-limited acceleration, not a curve error.
- **`steady_up_0.35`, `0.45`, `0.55`, `0.75`, `0.85`** (15.0 to 19.6 rpm): F-04, the mirror image. Residual +19.6, +18.0, +18.0, +15.0, +19.5 rpm (the model's tail is below the measured one); in-sample at the knots +13.8 to +18.0 rpm. Same cause.
- **`steady_up_0.12`** (42.0 rpm, +42 residual) **and `steady_up_0.18`** (18.0 rpm, -18 residual): F-04, flat low end of `curve.up`. The fit's `curve.up` is flat at 589 rpm for duty 0.09 to 0.2, while the real sweep reads 582 and 567 rpm at 0.12 and 0.18 here and 561, 522 and 582 rpm at 0.10, 0.15 and 0.20 in r1: a non-monotonic plateau that a monotone knot table cannot follow (in-sample `steady_up_0.15` was already -66 rpm). Not F-02: 0.12 is 0.035 above the fitted `start.duty` 0.085, outside the 0.03 threshold margin, and the threshold metrics themselves pass (below).
- **`steady_bias_up`** (0.01405 against 0.005) **and `steady_bias_down`** (0.009951): F-04, same cause as the steady points. The bias is the mean signed relative steady error of the points outside the threshold margin: +1.4 % going up, -1.0 % going down, which is the +15 to +20 rpm and -16 to -24 rpm pattern above expressed as a fraction. In-sample `steady_bias_down` was 0.008862 and failed as well.
- **`start_duty_rms`** (87.64 rpm against 30): F-04, start from rest (start kick, rate-limited acceleration from rest, first-pulse latency). In-sample the same metric was 82.22 rpm. `start_latency` passes narrowly (0.2 s against 0.21 s), so the first-pulse time is not the main part; the rms is carried by the acceleration out of rest. This one is a reading, not a decomposition: `start_duty_rms` is the rms over the whole `start` segment (no after-step exclusion), a different slice from the `rms_windowed` roles below.
- **`rms_windowed`** (60.54 rpm against 32): F-04. Squared error by segment role and by time since the command follows. Of the whole squared error, the roles F-04 names carry the larger part, see the `F-04 share` line.

| Role | Windows | Share of squared error | rms (rpm) | Mean residual (measured minus model, rpm) |
|------|---------|------------------------|-----------|--------------------------------------------|
| `step` | 480 | 23.0 % | 65.5 | -14.6 |
| `ramp_up` | 260 | 22.2 % | 87.5 | +2.4 |
| `sweep_up` | 280 | 21.4 % | 82.7 | +19.8 |
| `lead` | 38 | 14.3 % | 183.4 | +158.7 |
| `top` | 38 | 7.8 % | 135.2 | -77.4 |
| `repeat` | 288 | 7.0 % | 46.6 | -8.7 |
| `start` | 48 | 1.9 % | 59.4 | +53.1 |
| `sweep_down` | 312 | 1.4 % | 20.2 | +2.9 |
| `ramp_down` | 290 | 0.9 % | 16.4 | +0.5 |
| `rest` | 274 | 0.2 % | 7.5 | -0.9 |
| `stop` | 138 | 0.1 % | 9.2 | -1.1 |

By time since the command that opened the segment: up to 3 s 26.1 %, 3 to 8 s 57.9 %, over 8 s 16.0 %. (2446 windows; the windows within 1 s after a command are already excluded by the metric. The in-sample r1 split is similar: step 21.0 %, ramp_up 24.6 %, sweep_up 23.0 %, lead 9.3 %, top 7.9 %, repeat 9.1 %, start 1.9 %, down and rest roles 3.2 %.)

- **Thresholds (F-02):** none of the failing metrics is a threshold metric. `start_duty` and `stop_duty` both pass with a difference of 0 against 0.01, and no failing point carries the near-threshold flag. `start.duty` stays the `unobservable` stand-in from the base (0.085) and `stop.duty` the fit's `measured` 0.08 (PD-02 as amended).
- **New class:** none. No F-08-NN finding is opened.
- **Passing, for the record:** all 9 scored t90 steps (0.1 to 3.8 s against 5.45 s), `start_latency`, `start_duty`, `stop_duty`, `stop_duty_rms` (14.11 rpm), and the steady points `steady_down_0.25`, `0.18`, `0.12` and `steady_up_0.25`, `0.65`, `0.95`.

Outcome (08-05): fail: rms_windowed, start_duty_rms, steady_bias_down, steady_bias_up, steady_down_0.35, steady_down_0.45, steady_down_0.55, steady_down_0.65, steady_down_0.75, steady_down_0.85, steady_up_0.12, steady_up_0.18, steady_up_0.35, steady_up_0.45, steady_up_0.55, steady_up_0.75, steady_up_0.85

Route (08-05): F-04 model form to decimal phase 8.1; this hold-out is spent; 8.1 judges a new hold-out against tolerance sha256 403c2868ba3385a76ad737c72fc09d4577349ff7a8dacb0662bc0a18a488d8e9; criterion 3 not met in Phase 8 (maintainer decision 2026-12-07, "Measure, 8.1 on fail")

F-04 share (08-05): rms_windowed squared error by segment role on the hold-out: after-step acceleration (`step` 23.0 % + `repeat` 7.0 %) 30.0 %, start from rest (`start`) 1.9 %, the other upward-acceleration roles (`ramp_up` 22.2 %, `sweep_up` 21.4 %, `lead` 14.3 %, `top` 7.8 %) 65.7 %, downward and rest roles (`ramp_down`, `sweep_down`, `stop`, `rest`) 2.6 %; 84.0 % of the squared error lies in windows up to 8 s after a command (in-sample r1: 30.1 % step and repeat, 1.9 % start, 64.8 % other upward roles, 3.2 % downward and rest).

### Observations for the review (not findings, no verdict)

- The registered steady limit (13.62 rpm) is below what the fit reaches on its own recording: in-sample the fit already fails 16 of its 21 steady points, at its own knots, with 13.75 to 21.1 rpm (and `steady_up_0.15` at 66 rpm), see `## Tolerance (pre-registered, 08-05)`. The floor comes from the run-to-run pair values (6 rpm, one count of the 5 s tail), not from the model error of the lag form, so a fit of this model form cannot pass the steady family on any recording of this plan. That is stated, not acted on: the tolerance is frozen (P-04) and 8.1 judges against the same file.
- Fitted values far from the priors, as 08-01 recorded them: tau_up 4.892 s and tau_down 4.952 s (priors 1.0 and 2.5), coast_tau 0.259 s (prior 5.0), start.delay 0.023 s (prior 0.3), tach.noise_rpm 4.9, `curve.up` flat at 589 rpm for duty 0.09 to 0.2. The large `lead` (+158.7 rpm) and `top` (-77.4 rpm) residuals of the attribution above are consistent with the same slow fitted lag; that is a reading, not a test (the `lead` windows say the model is slower than the fan on the way up; why `top` runs the other way is not examined here).
- The in-sample verdict of the same fit against the same tolerance fails 19 of 37 metrics (information only), and against the provisional DefaultTolerance 3 of 35.

### Holder lines (reports/08/holder-events.txt, naming 08-05, verbatim)

```
Holder (08-05, task 2): off (before the hold-out)
Holder (08-05, task 2): on (after the hold-out run)
```

### Promotion preview

`reports/08/promoted-preview.toml` is `fit-r1.toml` with the comment header, `measured.tolerance` and the provenance entry of `measured.tolerance` changed, nothing else (diff of `reports/08/promoted-preview.diff`, timestamps of the two file headers dropped); it loads (`sil fan-analyze verify` accepts it). `stop.duty` stays `measured` and `start.duty` `unobservable`, as fit-r1.toml has them (PD-02 as amended). 08-06 commits exactly this content as `fans/arctic-p12-pro-pst-ln.toml`, only if the review below allows it. The substitution under which it would be promoted is the `Substitution (PD-01, approved 2026-12-07)` line of `## Bench (gate items 1-3)`; it is not restated here.

```diff
@@ -1,5 +1,7 @@
-# Written by sil fan-analyze fit; review it and its report before promoting it into the library (D-09).
-# Every value carries a provenance entry in [provenance].
+# Fan: ARCTIC P12 Pro PST LN (5-pack ACFAN00350A, single-fan page ACFAN00343A), measured on the Rev 4.0 B-sample (ESP32-C6).
+# Campaign: Phase 8 (analyze/calibration/arctic-p12-pro-pst-ln): fitted from r1 of plan cal-default, tolerance pre-registered
+# from r1..r3, judged once on the held-out recording of plan cal-holdout. PD-01 (08-FINDINGS.md): it replaces the plain Arctic
+# P12 PWM PST as the library default. Written by sil fan-analyze fit; every value carries a provenance entry in [provenance].
 schema = 2
 name = "ARCTIC P12 Pro PST LN"
 
@@ -41,7 +43,7 @@
 board = "wifi-fancontroller-rev4.0b"
 esphome = "2026.10.1"
 recording_sha256 = "d6f5f50d7c7cee1dd6666a92cedad36638daeb00e9629fe8fac1a3bc29da44b4"
-tolerance = "unverified"  # assumed
+tolerance = "tolerance.toml sha256 403c2868ba3385a76ad737c72fc09d4577349ff7a8dacb0662bc0a18a488d8e9: fail on arctic-p12-pro-cal-holdout-r1.ndjson"  # measured
 
 [provenance]
 "stop.duty" = "measured"
@@ -57,4 +59,4 @@
 "datasheet.airflow_m3h" = "datasheet:arctic_page"
 "datasheet.power_w" = "datasheet:arctic_page"
 "datasheet.ref_rpm" = "datasheet:arctic_page"
-"measured.tolerance" = "assumed"
+"measured.tolerance" = "measured"
```
