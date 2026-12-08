# Campaign: ARCTIC P12 Pro PST LN (Phase 8, OpenSpec change p12-pro-model)

The inputs and the fit candidate of the calibration of the fan that is really on the bench: ARCTIC P12 Pro PST LN
(5-pack ACFAN00350A, single-fan page ACFAN00343A), port 1 of the Rev 4.0 B-sample. The decisions behind these files
(PD-01..PD-10) are in `.planning/phases/08-arctic-p12-calibration/08-FINDINGS.md`; the refinement that produced the
shipped fan is OpenSpec change `p12-pro-model` (archived under `openspec/changes/archive/`). Nothing here is a
library file: `fans/arctic-p12-pro-pst-ln.toml` is `fit-c1-r2.toml` with a header and its score, promoted by a
reviewed commit.

**`tolerance.toml` no longer judges the fan.** The fan is judged by the score of `ROUNDS.md` (the mean
`rms_windowed` on the two unseen recordings) and the maintainer's acceptance; the pre-registered tolerance and the
per-family verdict of `verify` and `report` stay as information only (a later change removes that machinery).

| File | What it is | Decision |
|------|------------|----------|
| `base.toml` | schema 2 campaign base, the input of `run --base`, `fit --base` and `report --base`. Datasheet end points of the P12 Pro, `stop.duty` 0.075 and `start.duty` 0.085 as `unobservable:ramp_bracket` stand-ins | PD-02 |
| `plan-default.toml` | plan `cal-default`: the built-in `default` plan with every `step` and `repeat` dwell at 25 s (1385 s) | PD-03 |
| `plan-holdout.toml` | plan `cal-holdout`: the built-in `holdout` plan with every `step` and `repeat` dwell at 25 s | PD-03 |
| `fit-r1.toml` | the fit of recording r1 with `base.toml` (the Phase 8 candidate, plan 08-01; round 0's baseline) | PD-06 |
| `plan-rich-c1.toml`, `plan-rich-c2.toml` | plan `cal-rich`, seeds 1 and 2 (about 100 min each): rests, the ramp block of `cal-default`, a 1 % staircase up and down, then random jumps. Written by `gen-plan-rich.go`; regenerating gives the same bytes. Recorded as `testdata/real/arctic-p12-pro-cal-rich-c1/c2.ndjson.gz` | p12-pro-model D1 |
| `gen-plan-rich.go` | the generator of both rich plans (`go run gen-plan-rich.go -seed N -commit X`) | p12-pro-model D1 |
| `ROUNDS.md` | the rules, the round table (rounds 0 to 3, scores) and the evidence of every round | p12-pro-model D3, D4 |
| `fit-c1-r1.toml` | round 1: the fit of c1 with the one-lag model (reverted, kept as evidence) | p12-pro-model |
| `fit-c1-r2.toml` | round 2: the fit of c1 with `--tau2` (two lags); the shipped fan, score 66.4 rpm | p12-pro-model |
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

In `base.toml` and `fit-r1.toml`, `stop.duty` and `start.duty` carry one provenance kind, `unobservable`; the rich
plans' ramp block measures both, so `fit-c1-r2.toml` and the shipped file have them `measured`. `assumed` is used
for neither of them anywhere in the chain.
