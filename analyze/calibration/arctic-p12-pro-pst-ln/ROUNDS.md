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
| 1 | data: fit `c1`, unchanged model (`fit-c1-r1.toml`) | c1 | 76.3 (c1) | 73.6 | 65.1 | 69.4 | 60.0 / 60.7 / 60.9 | reverted (69.4 ≥ 68.2) | 4a4efb7 |
| 2 | model: second lag `dynamics.tau2_s`, fitted with `--tau2` (`fit-c1-r2.toml`) | c1 | 74.0 (c1) | 70.0 | 62.8 | 66.4 | 57.6 / 58.2 / 58.5 | kept (66.4 < 68.2); stop rule fired | be1a02f |
| 3 | model: lag growing at low speed, `dynamics.lag_speed_exp`, fitted with `--tau2 --lag-speed` (run at the maintainer's request after the stop rule) | c1 | 74.0 (c1) | 69.1 | 63.2 | 66.2 | 57.7 / 58.3 / 58.7 | reverted: k fitted 0.008, and k = 0 scores 66.0, so the change does not cause the drop | 19b91c8 |

Round 0's hold-out value matches 08-FINDINGS (60.5 rpm). On c2, `fit-r1.toml` scores 75.9 rpm (78.7 on c1, for information): the rich plans spend more time in the low band, where its biggest errors are (steady_up 0.09–0.15 off by 66–138 rpm, start-duty rms 82.6).

### Round 1

**Result: reverted.** The score rises from 68.2 to 69.4 rpm: c2 improves (75.9 to 73.6) but the hold-out gets worse
(60.5 to 65.1). `fit-r1.toml` stays the candidate. `fit-c1-r1.toml` is kept in the repository as this round's
evidence, not as a candidate.

**Steady curve (the round's evidence).** Up and down coincide above 0.3 duty: within ±6 rpm, one count step at 2 PPR,
on both c1 and c2. Between 0.1 and 0.45 down sits 3–12 rpm above up. The 70 rpm gap in `fit-r1.toml` (735 vs
804 rpm at 0.3) is gone, so it came from cal-default's short dwells, not from the fan. Both curves fit in 52 (up)
and 53 (down) points.

**Why the score did not improve.** The in-sample rms on c1 is 76.3 rpm, only 2.4 below `fit-r1.toml` on the same
recording (78.7): a better curve barely helps while the error is dominated by the shape of the step response. The
report (`reports/p12/round1.html`, c1 fitted, c2 as hold-out) shows that shape:

| | t10 (mean step) | t50 (mean step) | t90 (mean step) | median t50 | median t90 |
|---|---|---|---|---|---|
| measured, c1 | 0.40 s | 4.03 s | 10.25 s | 4.44 s | 9.36 s |
| model, c1 | 0.26 s | 3.04 s | 10.15 s | 3.50 s | 10.94 s |
| measured, c2 | 0.87 s | 4.58 s | 11.35 s | 4.73 s | 9.69 s |
| model, c2 | 0.24 s | 3.10 s | 9.95 s | 3.48 s | 10.56 s |

The measured response starts later and ends sooner than one lag can: an S-shape. That is round 2's evidence.
A likely reason the hold-out got worse (inferred, not tested): the hold-out has cal-default's short dwells, like r1,
and `fit-r1.toml`'s artificial up/down gap partly stands in for the missing second lag on such dwells.
By start speed (c1, median t50 measured/model): below 700 rpm 5.38/3.50 s, 700–1200 4.74/3.43 s, 1200–1700
3.78/3.26 s, from 1700 4.18/3.62 s. The fan is slowest at low speed, which is round 3's candidate.

**Parameter spread** (fit of c2, scored on c1: 76.9 rpm): tau_up 5.10 / 5.50 s, tau_down 5.29 / 5.23 s, coast_tau
0.274 / 0.225 s, start delay 0.013 / 0.017 s, stop duty 0.08 / 0.08, start duty 0.090 / 0.090 (c1 / c2). Curve
points agree within 10 rpm. tau_up is the least firmly pinned (8 %).

**Drift check.** The repeat block (lead 0.5, then 0.9 / 0.5 three times, 25 s each; speed over the last 5 s of each
dwell) reads 1109–1121 rpm at 0.5 and 1788–1800 rpm at 0.9 in r1, r2, r3, c1 and c2 alike: within one count step
(6 rpm). The fan did not drift between Phase 8 and this campaign.

**Stop rule.** Not fired (it applies to kept rounds only). Round 2 goes ahead.

### Round 2 (written before its code)

**Change.** Model: an optional second first-order lag `dynamics.tau2_s` in series with the existing lag while the fan
runs (tau_up / tau_down stay the first lag and keep their up/down choice; coast below `stop.duty` is unchanged).
Absent or 0 means one lag, so every existing fan file behaves as before. Fit: `tau2_s` becomes one more Nelder–Mead
coordinate in log space, bounded 0.05–10 s. Candidate: fit of c1 into `fit-c1-r2.toml`; to be kept it must score
below 68.2 rpm.

**Evidence** (round 1 report, superimposed-steps and response-time graphs, c1). One lag puts t90/t50 at 3.32 and
starts at its fastest; two equal lags put it at 2.32 with a slow start. The measured mean step has t50 4.03 s and
t90 10.25 s, a ratio of 2.54, between the two, and its value at 2.5 s is 0.34 against the model's 0.44. That points
to a second lag shorter than the first. Expectation from the ratio: tau2 roughly a third to a half of tau_up, with
tau_up falling from 5.1 s to about 3–4 s. If the fit puts tau2 at a bound, or the score does not drop, the S-shape is
not a series lag and the round is reverted.

### Round 2 result

**Kept, and refinement stops.** The score falls from 68.2 to 66.4 rpm (c2 70.0, hold-out 62.8), so the change is
kept and `fit-c1-r2.toml` is the promotion candidate. The drop is 2.6 % of the previous best, under the 10 % of the
stop rule, so round 3 is not run (tasks 8.1 and 8.2 are skipped).

**Fit.** `fan-analyze fit --tau2 --base base.toml` of c1: tau_up 4.164 s, tau_down 4.436 s, tau2 0.796 s, coast_tau
0.261 s, start delay 0.006 s, stop duty 0.08, start duty 0.090; curves unchanged from round 1. Every dynamics value
is identified: moving tau2 to 0.5x or 2x raises the objective by 613 and 1101 noise variances.

**Parameter spread** (fit of c2 with `--tau2`, scored on c1: 74.7 rpm; on the hold-out: 65.1): tau_up 4.16 / 4.12 s,
tau_down 4.44 / 3.77 s, tau2 0.80 / 1.38 s, coast_tau 0.261 / 0.251 s, start delay 0.006 / 0.003 s (c1 / c2). tau2
is the least firmly pinned value (the two fits differ by 53 % of their mean), and tau_down trades with it: their sums agree
better (5.23 / 5.15 s) than either value alone.

**What changed in the graphs** (`reports/p12/round2.html`, c1 fitted, c2 as hold-out). The model's mean step is now
S-shaped: on c1, t10 / t50 / t90 0.81 / 3.59 / 9.39 s against 0.40 / 4.03 / 10.25 s measured (round 1's model:
0.26 / 3.04 / 10.15 s); median t90 10.09 s against 9.36 s measured (round 1: 10.94 s). The median t50 is still
fast (3.78 against 4.44 s), and almost all of that is at low start speed:

| start speed (c1) | measured t50 | model t50 | measured t90 | model t90 |
|---|---|---|---|---|
| below 700 rpm | 5.38 s | 3.76 s | 10.11 s | 10.09 s |
| 700–1200 rpm | 4.74 s | 3.75 s | 9.51 s | 9.69 s |
| 1200–1700 rpm | 3.78 s | 3.78 s | 7.85 s | 9.59 s |
| from 1700 rpm | 4.18 s | 3.94 s | 8.74 s | 10.80 s |

**Worst segments** (c1): short steps of the random part through the low band and the start, each 2–9 s: the ramp
step 0.08 → 0.09 (432 rpm rms), 0.23 → 0.165 (432), 0.07 → 0.145 (386), 0 → 0.165 (371), 0 → 0.23 (368).

**Left for later** (not a round: the stop rule ended refinement). The remaining error is a fan that responds more
slowly at low speed than at high speed, and starts from rest that the model gets wrong over short dwells. Round 3's
candidate, a lag that grows at low speed, addresses the first.

### Round 3 (written before its code)

**Why it runs.** The stop rule fired after round 2 (a 2.6 % drop). On 2026-12-08 the maintainer asked for round 3
anyway ("Add round 3, then continue with 10.2"). Every other rule stands: the change is kept only if the score goes
below 66.4 rpm, and no round follows it. If it is kept, the shipped `fans/arctic-p12-pro-pst-ln.toml` is replaced
by the round 3 fit in its own commit.

**Change (model).** An optional exponent `dynamics.lag_speed_exp` (k, 0 to 2; absent or 0 means today's lags). For a
running fan, every lag of the step (tau_up_s or tau_down_s, and tau2_s) is multiplied by
(max_rpm / max(rpm, min_rpm))^k, where rpm is the fan's speed at the start of the 10 ms model step, and max_rpm and
min_rpm are the curve extremes. tau_up_s, tau_down_s and tau2_s therefore become the lags at full speed, and a
slow fan responds more slowly. A stopped fan's coast is unchanged. It is fitted with `--lag-speed`, beside `--tau2`.

**Evidence** (round 2 report, the response-time graph coloured by start speed, c1; table in "Round 2 result"). The
model's t50 is flat at 3.75–3.94 s across start speeds, while the measured t50 falls from 5.38 s below 700 rpm to
3.78 s at 1200–1700 rpm. The measured t90 also falls with speed (10.11 to 7.85 s), while the model's stays at
9.6–10.8 s. A lag that shrinks as speed rises fits both columns. The two worst-segment families point the same way:
short steps through the low band (0.08 → 0.09, 0.23 → 0.165) are the slowest measured responses.

**Expected signature.** In the round 3 report, the model's t50 below 700 rpm moves up towards 5.4 s, its t90 at
1200–1700 rpm moves down towards 7.9 s, and the fitted k is clearly above 0 on c1 and on c2.

### Round 3 result

**Reverted.** The fitted exponent is 0.008 on c1 and 0.004 on c2: both recordings say the lags do not grow at low
speed in this form. The score is 66.2 rpm (c2 69.1, hold-out 63.2), 0.25 rpm under round 2's 66.4, but the change
is not what lowered it: the same fit with k set to 0 scores 66.0 (c2 69.08, hold-out 62.81). The drop comes from the
two-lag model settling at a slightly different optimum (tau_up 4.00 s, tau_down 4.12 s, tau2 1.03 s against round
2's 4.16 / 4.44 / 0.80 s), which is within the c1/c2 spread of round 2 (tau2 0.80 / 1.38 s). The keep rule keeps a
change only if it lowers the score, so the code (e1e3ac3, 19b91c8) is reverted and `fit-c1-r2.toml` stays the
shipped fan. The round 3 fits are not committed: they hold a key the reverted loader refuses
(`reports/p12/fit-c1-r3.toml`, `fit-c2-r3.toml`, local only).

**Spread** (fit of c2, scored on c1: 75.3; hold-out 65.3): tau_up 4.00 / 3.51 s, tau_down 4.12 / 3.08 s, tau2 1.03 /
1.89 s, k 0.008 / 0.004 (c1 / c2). Every value was identified (no flat entry), k included: the recordings constrain
it, and it is 0.

**The synthetic check held.** A two-lag fan with k 0.5 simulated on plan-rich-c1 came back at k 0.504 (taus within
15 %), so the fit could have found a real speed-dependent lag of this form.

**What is left.** The low-speed t50 gap of round 2 (5.4 s measured against 3.8 s modelled below 700 rpm) is not a
lag that scales with speed as a power law. Candidates for a later change, not rounds of this one: a dead time or
slew limit in the fan's own controller at low speed, or a duty-dependent rather than speed-dependent response.

No round follows (the stop rule, and round 3 was the last allowed).

## Acceptance

**Accepted by the maintainer on 2026-12-08.** The final report of the shipped `fans/arctic-p12-pro-pst-ln.toml`
(c1 fitted; c2 and the hold-out r1 as unseen recordings, `reports/p12/final-c2.html` and `final-holdout.html`,
local only) was put to the maintainer, who answered "Add round 3, then continue with 10.2". Round 3 was reverted,
so the shipped fan is the reviewed file, unchanged. Its scores: c1 74.0, c2 70.0, hold-out 62.8, score 66.4 rpm;
r1 / r2 / r3 57.6 / 58.2 / 58.5 rpm.
