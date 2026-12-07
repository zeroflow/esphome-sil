# Campaign: ARCTIC P12 Pro PST LN (Phase 8)

The inputs and the fit candidate of the calibration of the fan that is really on the bench: ARCTIC P12 Pro PST LN
(5-pack ACFAN00350A, single-fan page ACFAN00343A), port 1 of the Rev 4.0 B-sample. The decisions behind these files
(PD-01..PD-10) are in `.planning/phases/08-arctic-p12-calibration/08-FINDINGS.md`. Nothing here is a library file:
`fans/` is written only by plan 08-06, after the maintainer accepts the report.

| File | What it is | Decision |
|------|------------|----------|
| `base.toml` | schema 2 campaign base, the input of `run --base`, `fit --base` and `report --base`. Datasheet end points of the P12 Pro, `stop.duty` 0.075 and `start.duty` 0.085 as `unobservable:ramp_bracket` stand-ins | PD-02 |
| `plan-default.toml` | plan `cal-default`: the built-in `default` plan with every `step` and `repeat` dwell at 25 s (1385 s) | PD-03 |
| `plan-holdout.toml` | plan `cal-holdout`: the built-in `holdout` plan with every `step` and `repeat` dwell at 25 s | PD-03 |
| `fit-r1.toml` | the fit of recording r1 with `base.toml` (the promotion candidate, plan 08-01) | PD-06 |
| `tolerance.toml` | the pre-registered tolerance (`provisional = false`): the output of `sil fan-analyze repeat fit-r1.toml r1 r2 r3` under the rule PD-05 (`compare.CalibrationRule`; see "Pre-registered tolerance" in `analyze/README.md`). Committed before the hold-out is recorded; never edited by hand | PD-05, F-09 |

`TestCalibrationPlansDeriveFromBuiltins` (internal/analyze/measure) pins that both plans are the built-ins plus the
25 s dwells; `TestCalibrationRecordings` and `TestCalibrationFitR1` (internal/cli) pin the recordings and the fit;
`TestCalibrationTolerancePinned` (internal/cli) re-derives `tolerance.toml` byte for byte from `fit-r1.toml` and
r1..r3.

## Order

1. The inputs (`base.toml`, both plans) are committed before any recording of this phase is judged.
2. r1 is recorded on the real board with `sil fan-analyze run --plan plan-default.toml --base base.toml`, fitted
   (`fit-r1.toml`) and committed as `testdata/real/arctic-p12-pro-cal-default-r1.ndjson`. The fit is made on r1
   alone (PD-06).
3. r2 and r3 are the repeatability pass of the same plan (PD-05); they are never fitted.
4. The tolerance file of plan 08-05 is committed before the hold-out (`plan-holdout.toml`) is recorded.

`stop.duty` and `start.duty` carry one provenance kind, `unobservable`, from `base.toml` through `fit-r1.toml`
to the promoted library file. `assumed` is used for neither of them anywhere in the chain.
