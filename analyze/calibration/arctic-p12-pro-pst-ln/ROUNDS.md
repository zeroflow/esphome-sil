# Refinement rounds of the ARCTIC P12 Pro PST LN model

The round record of OpenSpec change `p12-pro-model` (design.md decisions 3 and 4). Every round makes one
change, is written down here with its evidence before it is implemented, and is then scored and kept or
reverted by the rules below.

## Rules

**Candidate.** The fit of `c1` (`testdata/real/arctic-p12-pro-cal-rich-c1.ndjson.gz`) with `base.toml`.

**Score.** The mean of `rms_windowed` from `sil fan-analyze verify <fit> <recording>` on the two unseen
recordings: `c2` (`arctic-p12-pro-cal-rich-c2.ndjson.gz`) and the hold-out
(`arctic-p12-pro-cal-holdout-r1.ndjson`). No fit ever uses either. The in-sample value on `c1` and the values on
r1–r3 (`arctic-p12-pro-cal-default-r1..r3.ndjson`) are recorded for information only.

**Parameter spread.** A second fit, of `c2`, scored on `c1`, shows how firmly each parameter is pinned. It is
information, not the candidate.

**Keep rule.** A round's change is kept only if the score goes below the best so far. Otherwise it is reverted
in code and data, the previous best stays the candidate, and the row says reverted with both scores.

**Stop rule.** No round after round 3. Refinement also stops when a kept round lowers the score by less than
10 % of the previous best; the best-scoring model so far is then the promotion candidate.

**Rounds, ordered by evidence.**

| Round | Change | Evidence to look at |
|---|---|---|
| 0 | none: `fit-r1.toml` scored as the baseline | — |
| 1 | data: fit `c1` with the unchanged model | steady-curve graph: up and down coincide above about 0.3 duty |
| 2 | model: a second lag `dynamics.tau2_s` in series for a running fan; optional, absent means one lag | superimposed-steps and response-time graphs: an S-shape with t10 / t50 / t90 ≈ 1.4 / 4.5 / 9.5 s |
| 3 | chosen from the round 2 graphs and written down first (candidate: a lag that grows at low speed) | response-time graph coloured by start speed; worst-segments table |

**Tool.** Every value below is from the campaign binary `reports/p12/sil` (not committed), built with
`make build` at the commit in the last column. It is rebuilt only when a round changes model or fit code.

## Round table

All values are `rms_windowed` in rpm. Score = mean of the c2 and hold-out values.

| Round | Change | Fit recording | In-sample rms | c2 rms | Hold-out rms | Score | r1 / r2 / r3 rms | Kept? | Tool commit |
|---|---|---|---|---|---|---|---|---|---|
| 0 | none (baseline `fit-r1.toml`) | r1 | 55.9 (r1) | 75.9 | 60.5 | 68.2 | 55.9 / 56.6 / 56.7 | baseline | 4a4efb7 |

Round 0's hold-out value matches 08-FINDINGS (60.5 rpm). On c2, `fit-r1.toml` scores 75.9 rpm (78.7 on c1, for information): the rich plans spend more time in the low band, where its biggest errors are (steady_up 0.09–0.15 off by 66–138 rpm, start-duty rms 82.6).
