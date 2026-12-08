# fan-calibration Specification

## Purpose

Defines how a real fan on the bench becomes a library fan file: what is measured, how recordings are stored, how the model is refined in a bounded number of rounds, how a round is scored, and when the result is promoted to the library default.

## Requirements

### Requirement: Rich calibration plan
The calibration plan SHALL be generated from a seed by a committed script, and SHALL contain in order: a rest, the threshold ramp of plan `cal-default` (`ramp_up` and `ramp_down`, which `fit` needs), a settled staircase up and then down, a designed jump set, a seeded random part and a closing repeat block. The staircase uses 1 % levels from 0.02 to 0.20 and 2 % levels above, at least 20 s per level.

#### Scenario: Plan structure
- **WHEN** `plan-rich-c1.toml` is loaded by `sil fan-analyze run --plan`
- **THEN** it has the threshold ramp, then 59 `sweep_up` levels followed by 59 `sweep_down` levels of at least 20 s, then the jump set, then the random part, then the repeat block, and the whole plan is at most 7200 s and 2000 segments

#### Scenario: Reproducible generation
- **WHEN** the generator script is run again with the seed recorded in the plan's header comment
- **THEN** it writes a byte-identical plan file

#### Scenario: Seeds differ only in the random part
- **WHEN** `plan-rich-c1.toml` and `plan-rich-c2.toml` are compared
- **THEN** their ramp, staircase, jump and repeat parts are identical and their random parts differ

#### Scenario: Offline dry run
- **WHEN** a plan is measured with `sil fan-analyze simulate` on the current best fan file
- **THEN** `fit`, `verify` and `report` complete on the simulated recording before the plan is run on the bench

### Requirement: Compressed recordings
Every `sil fan-analyze` verb that reads a recording SHALL read gzip-compressed NDJSON as well as plain NDJSON, and give the same result for both.

#### Scenario: Same fit from both forms
- **WHEN** `fit` runs once on a recording and once on its `gzip -n -9` copy
- **THEN** the two fan files are byte-identical

#### Scenario: Committed calibration recordings
- **WHEN** a calibration recording is committed under `testdata/real/`
- **THEN** it is the gzip of the bytes `run` wrote, with its sha256 line in `testdata/real/README.md`, committed before any fit of it

### Requirement: Bounded refinement rounds
Refinement SHALL run at most three rounds after a baseline round 0, and each round SHALL make exactly one model or data change. Rounds SHALL stop early when a kept round lowers the score by less than 10 %. A round's change SHALL be written down with its graph evidence before it is implemented.

#### Scenario: Budget exhausted
- **WHEN** round 3 has been scored
- **THEN** no further round is started and the best-scoring model so far is the promotion candidate

#### Scenario: Diminishing return
- **WHEN** a kept round lowers the score by less than 10 % of the previous best
- **THEN** refinement stops and the best-scoring model so far is the promotion candidate

### Requirement: Score on unseen recordings and a keep rule
A round's score SHALL be the mean `rms_windowed` from `sil fan-analyze verify` over recordings no fit used: `c2` and the existing hold-out recording. A change SHALL be kept only if it lowers the score below the best so far. Every round SHALL be recorded in `ROUNDS.md` with its change, in-sample and unseen values, score and keep decision.

#### Scenario: Improving round
- **WHEN** a round's fit of `c1` scores lower than the best so far
- **THEN** the change is kept and its row in `ROUNDS.md` says kept

#### Scenario: Worse round
- **WHEN** a round's fit of `c1` scores equal to or higher than the best so far
- **THEN** the change is reverted in code and data, the previous best stays the candidate, and the row says reverted with both scores

### Requirement: Existing fan files unchanged by model additions
A parameter added to the model by a round SHALL be optional, and its absence SHALL reproduce the previous behaviour exactly.

#### Scenario: Existing fan files
- **WHEN** the v0.1.0 fan fixtures, the synthetic Arctic and the shipped Noctua file are replayed after a round added a parameter
- **THEN** their replay is identical to the replay before the round

### Requirement: Acceptance and promotion
The best model SHALL be promoted only after the maintainer accepts its report. On promotion the measured ARCTIC P12 Pro PST LN SHALL become the library default and the plain Arctic P12 SHALL leave the library. No pass/fail tolerance gates the promotion; the unseen-recording score is reported with the fan.

#### Scenario: Promotion
- **WHEN** the maintainer accepts the final report
- **THEN** `fans/arctic-p12-pro-pst-ln.toml` is the best model, `fanlib.DefaultFan` is `arctic-p12-pro-pst-ln`, `fans/arctic-p12-pwm-pst.toml` is gone, and `make check` and the e2e suite pass

#### Scenario: Default fan in a fresh instance
- **WHEN** `sil up` starts without `--fan`
- **THEN** every port runs `arctic-p12-pro-pst-ln`

#### Scenario: Tests do not depend on the default
- **WHEN** the default fan changes
- **THEN** e2e, engine, supervisor and contract tests that pin the v0.1.0 or synthetic fan still pass, because they name their own fan
