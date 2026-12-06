# Phase 7 findings (SC2, D-11)

What the first real fan recordings show, through the whole Phase 6 chain (`run`, `fit`, `verify`, `report`), written
down before the hardening plans (07-09..07-12) build on it. The dispositions below were written as proposals and
were **accepted by the maintainer on 2026-11-15** at the 07-08 Task 3 checkpoint (see "Maintainer decision" and
"Inputs from 07-08 findings" at the end). This file names no device address, key, SSID or MAC.

## Setup

| Item | Value |
|------|-------|
| Date | 2026-11-15 |
| Board | `wifi-fancontroller-rev4.0b`, measuring firmware `fw=c6-2026.10.1` (07-06; sha256 in `testdata/real/README.md`), ESPHome 2026.10.1 |
| Fan | **ARCTIC P12 Pro PST LN**, ACFAN00350A (5-pack), datasheet ACFAN00343A: 450-2000 rpm, 2 pulses/rev, 0 dB mode (stops below 5 % duty), start voltage 3.3 V, 0.11 A at 12 V. One fan on port 1, ports 2..4 empty. It is **not** the plain P12 PWM PST the plan and `fans/arctic-p12-pwm-pst.toml` assume |
| Plans | the built-in `default` (102 segments, 1205 s) and `holdout` (97 segments, 1135 s), unchanged (D-10) |
| Commands | `sil fan-analyze run --device ... --port 1 --plan <p> --out ...` (defaults 50 ms x 10, no preflight, no abort handling: the bare run of 07-05), `fit ... --base fans/arctic-p12-pwm-pst.toml`, `verify` (in-sample on the default recording, hold-out on the holdout recording), `report --holdout` |
| Recordings | `testdata/real/arctic-p12-default-r1.ndjson` sha256 `09c57e3b...6528`, `arctic-p12-holdout-r1.ndjson` sha256 `d6705e1a...55b6` (full values in `testdata/real/README.md`) |
| Exit codes | run 0 (both), fit 0, verify in-sample 1 (`tolerance_exceeded`), verify hold-out 1 (`tolerance_exceeded`), report 0 (verdict FAIL). No exit 2 anywhere |
| Working files | `reports/07/` (git-ignored): every JSON result, stderr, the fitted file and `report.html` |

The board came to the first run from the S4 era state: all fans at 100 % with no client (the fail-safe), the fan at full speed.
Both runs started from that state (see "First-segment check").

## Delivered

| What | Value |
|------|-------|
| Sample period | 50 ms (device time), batch 10 (S2 choice). Spacing \|dt - 50 ms\|: p50 1 us, p99 27 us (default) / 22 us (holdout), max 1.37 / 1.41 ms. Mean 49.99999 ms. Matches S2 (p99 0.028 ms, isolated worst 1.42 ms) |
| Holes | **0** in both runs (default 24100 samples, holdout 22700); `seq` contiguous. Gap rule inputs of S2 stand (0 holes in 47,840 records) and now in 46,800 more |
| Lines | per recording: 1 `hdr`, one `cmd` per segment (102 / 97), one `s` per sample `{"k":"s","seq","t_us","n"}`. 24203 lines, 1,312,789 B (default); 22798 lines, 1,236,679 B (holdout) |
| Header | `tool` (`sil v0.1.1-...+dirty`), `board`, `port`, `sample_ms`, `date`, `esphome`, `plan`. No firmware id, batch, ledc depth or fan label (see the rec_schema decision) |
| Origin | `t_us`, `seq` and `n` are the board's own device time, sequence and cumulative PCNT count since boot (first default sample: `seq` 255690, `n` 1,599,057); nothing starts at 0 and nothing needs to |
| Applied duty | every one of the 199 `cmd` duties is an exact multiple of 1/2047 (e.g. plan 0.02 is recorded as 0.020029...); the 11-bit ledc depth is therefore readable from the file |
| Segment timing | measured dwell of each segment equals its plan dwell to 0.6 ms at most (e.g. 20.0003 s, 6.0000 s, 14.9830 s for the last one, which the end event cuts); the first sample comes 33 ms after the `cmd` |
| Latency | not in the recording (device-stamped). S2/S6 stand: arrival p99 465 / 456 ms, host-to-effect p99 18.5 ms. `run.json` reports no cross-check; that is 07-09's |
| Wall time | about 20 min per recording (plan length plus a few seconds of dial and teardown) |
| Fixture size | 1.31 MB and 1.24 MB: at 50 ms each is about twice the plan's 0.7 MB estimate (made at 100 ms), but both are far under the 5 MB bar; committed as they are |

## Fan

Base (`fans/arctic-p12-pwm-pst.toml`, the plain P12) against the fit of the default recording (`fit` exit 0, no warnings,
7 s, two runs byte-identical):

| Value | Base (plain P12, assumed) | Fitted | Provenance written | Real-data note |
|-------|---------------------------|--------|--------------------|----------------|
| `tach.noise_rpm` | 20 (assumed) | **12.4** | measured | my estimate from settled 0.4/0.5 duty segments: sd 15-16 rpm of overlapping 1 s windows; pulse quantisation alone (30 rpm per pulse) is 8.7 rpm |
| `tach.ppr` | 2 | 2 (copied) | assumed | datasheet confirms 2 |
| `dynamics.tau_up_s` | 1.0 | **4.911** | measured | the fan accelerates slowly (below) |
| `dynamics.tau_down_s` | 2.5 | **4.984** | measured | |
| `dynamics.coast_tau_s` | 6.0 | **0.233** | measured | not a coast: the tach hard-cuts 0.23 s after a stop (below) |
| `start.delay_s` | 0.4 | **0.047** | measured | first tach pulse after a start comes 0.38..0.48 s after the command (segs 8, 42, 93, 95); see F-04 |
| `stop.duty` | 0.05 (datasheet) | 0.05 | **unobservable** (stand-in = base) | observed stop on the ramp down is at 0.07 (see "Stop-duty data") |
| `start.duty` | 0.10 | 0.10 | **unobservable** (stand-in = base) | observed start on the ramp up is at 0.0899 |
| `curve.up` (duty: rpm) | 0.05: 200 ... 1.0: 1800 | 0.09..0.2: 592, 0.3: 738, 0.4: 920, 0.5: 1104, 0.6: 1278, 0.7: 1452, 0.8: 1620, 0.9: 1794, 1.0: 1998 | measured | settled 100 % reads 2010 rpm; datasheet 2000 |
| `curve.down` | 0.05: 200 ... 1.0: 1800 | 0.08: 440, 0.1: 452, 0.15: 534, 0.2: 616, 0.3: 804, 0.4: 960, 0.5: 1124, 0.6: 1284, 0.7: 1458, 0.8: 1630, 0.9: 1800, 1.0: 2002 | measured | |
| `datasheet.*` | 95.7 m3/h, 1.2 W, ref 1800 | copied | datasheet:arctic_page | **wrong fan**: these are the plain P12's. The fitted file must not be promoted (F-03) |

Identifiability (noise variances; `flat` means the recording does not constrain the value): `stop.duty` lo +1126, hi -572 (flat);
`start.duty` lo -611, hi +2713 (flat); `start.delay_s` lo -14.0, hi +84.4; `tau_up_s` +1020 / +2344; `tau_down_s` +491 / +988;
`coast_tau_s` +17.9 / +44.6 (not flat; the low side is under the flatness bar of 20 but the high side is not). A negative
delta means moving that way **improves** the whole-recording objective.

**Did Nelder-Mead converge on real data, and is the LM fallback needed (STATE concern, identifiability in the count domain)?**
It converged to a deterministic answer with no warning, and the four dynamics values are identifiable (every delta well above
20). Nothing in this data calls for the LM fallback. The concern shows up somewhere else: the two duty thresholds are written
`unobservable` although the data bound them (F-02), and `start.delay_s` sits at a value 0.35 s below the observed first-pulse
latency (F-04). Both are rule and model-form issues, not optimiser failures.

**What the fan does (default recording, 1 s windowed rpm, last 2 s of each dwell):**

- Full speed 2010 rpm (67 pulses/s) at 100 %; at 0.3: 750 (up) / 805 (down); 0.5: 1110 / 1125; 0.9: 1800 (both); the plateau
  for 0.08..0.14 is about 440..500 rpm (the datasheet's 450 rpm minimum).
- Up and down curves differ by 30-55 rpm at 0.2-0.4 duty (settled in both, slope of the last 4 s within +/-8 rpm/s) and agree
  from 0.5 up. The fit captures it (738 vs 804 at 0.3).
- **Start and stop have a hysteresis in the 0 dB mode:** on the ramp up the fan is still at 0 counts at cmd duty 0.0801 and
  runs at 0.0899; on the ramp down it runs at 0.0801 (440 rpm) and has 0 counts at 0.0699. The datasheet's "below 5 %" is
  not where this fan stops.
- **Slow acceleration, rate-limited rather than first order:** from rest to 100 % the 1 s windows read 210, 520, 760, 930,
  1110, 1290, 1410, 1560, 1660, 1770, 1860 ... 2000 at 16 s (90 % of 2010 at about 10 s); 0.3 to 0.7 takes the whole 15 s dwell
  and is still rising (+12 rpm/s at the end). The rate is about 300 rpm/s in the first second after a start, falling to about
  90 rpm/s near the top; mid-range steps (0.3 to 0.7, 0.4 to 0.9) run at 30..120 rpm/s.
- **Start kick:** the first start from rest at 0.09 reads 705 rpm in the last 2 s of its dwell, then 585 at 0.10, then settles at
  about 495 at 0.12-0.14. The fan overshoots its steady rpm when it starts.

## First-segment check (predicted misfit)

Predicted: the real fan enters segment 0 (rest) from the 100 % fail-safe, so the measured rpm decays during the first rest
while the replay starts at rest and reads 0. **Confirmed, in a smaller and sharper form than predicted, and with a consequence
the plan did not foresee.**

| Quantity | Real, default | Real, holdout | Replay of the fitted file |
|----------|---------------|---------------|---------------------------|
| counts in the 20 s first rest | 13 | 13 | 0 |
| first-2-s mean rpm | 195 | 195 | 0 |
| rpm of the last 2 s | 0 | 0 | 0 |
| shape | 3,4,3,3 counts per 50 ms (the 2000 rpm rate, unchanged) until +0.23 s, then 0 from +0.28 s | same | n/a |

There is no decay: the tach keeps the full-speed rate for 0.23 s after the duty drops to 0, then stops dead. A later stop
(seg 94, from 2010 rpm) does the same (last count +0.233 s, 14 counts); a stop from 440 rpm (seg 84) cuts at +0.03 s. That is
the "coast" the fit calls `coast_tau_s` = 0.233 s (F-05).

The consequence is in `compare.startDuty`: a fan that "already turned" in the span before the first `ramp_up` (13 pulses >= the
latency pulses) is flagged `running`, and its start duty is taken as that of the first ramp_up span (0.02). The replay starts
at rest and reports its true start (0.10 with the stand-in), so **`start_duty` scores 0.08 duty against a limit of 0.02
(in-sample) and 0.07 (hold-out) purely because of the 13 counts in the first rest**. The same recording carries the real start
at 0.0899. (F-01.) The 07-09 preflight will always hold 100 % before segment 0, so every real run enters the first rest this way.

## Repeatability

The repeat block (three passes of two duties, D-32) is the only repeatability the verdict uses; the counts show how tight it is.

| Quantity | Default | Holdout |
|----------|---------|---------|
| counts in the 15 s at the high duty, passes 1/2/3 | 782 / 782 / 782 (0.9) | 660 / 662 / 663 (0.75) |
| counts in the 15 s at the low duty, passes 1/2/3 | 663 / 664 / 662 (0.5) | 570 / 569 / 570 (0.4) |
| verdict `repeatability.steady` (rpm) | **2.45** | **2.43** |
| verdict `repeatability.rms` (rpm) | **11.39** | **9.91** |
| verdict `repeatability.t90` (s) | **0.196** | **0.238** |
| pairs, source | 3, `repeat_block` | 3, `repeat_block` |

Pass-to-pass counts differ by at most 2 of about 780 (0.26 %), and the two recordings, taken 20 minutes apart, agree to a few
counts on every shared feature (13 counts in the first rest, the start at 0.0899, the stop at 0.0699, 113 against 114 counts at the
first running ramp step). Real tach noise: `noise_rpm` 12.4 (fit), `rms` repeatability 10-11 rpm. The synthetic assumption of
20 rpm was too pessimistic for this fan; the 30 rpm pulse quantisation is a floor of 8.7 rpm.

## Verdicts

Provisional synthetic tolerance (`DefaultTolerance`, Phase 6 D-34: regression only; a fail on a real fan is a finding, not a bug). Both
verdicts fail on the same four metrics, which is the central result of the first session:

| Verdict | Metrics | Failing | Value (limit) |
|---------|---------|---------|----------------|
| in-sample (default recording, fitted from it) | 35 | 5 | `steady_up_0.15` 69.99 rpm (60); `start_duty` 0.08 (0.02); `start_duty_rms` 139.7 rpm (40); `stop_duty_rms` 113.1 rpm (40); `rms_windowed` 85.73 rpm (32) |
| hold-out (holdout recording, unseen duties) | 32 | 4 | `start_duty` 0.07 (0.02); `start_duty_rms` 153 rpm (40); `stop_duty_rms` 116.5 rpm (40); `rms_windowed` 90.07 rpm (32) |

- **Everything about steady speed generalises.** On the hold-out all 19 steady metrics pass (worst `steady_up_0.12` 43.5 rpm
  against 70; the others 0..24 against 60), all five scored `t90` metrics pass (0.1..1.0 s against 2.5..3.4 s), `start_latency` is 0.1 s
  (0.5), both `steady_bias` are under 0.8 % (3 %). `stop_duty` is 0.02 on both, exactly at its limit, which passes.
- The G-WR-03 fix holds on the real board's quantised duties: metric names are plan-named (`steady_up_0.15`, `t90_step2_0.3_0.7`)
  and the whole set is present (35 and 32 metrics, `skipped` empty). It is smaller than the synthetic set (36 and 36); F-06.
- A hand check, **not a fit and not a fixture**: setting `start.duty` 0.089 and `stop.duty` 0.07 by hand in a scratch copy of the
  fitted file leaves 4 of 35 failing (`steady_up_0.15` 66, `start_duty` 0.07 from F-01, `start_duty_rms` 82.4, `rms_windowed`
  61.7) and cuts the whole-run segment-mean rms from 75 to 44.5 rpm. What is left is the spin-up from rest at low duty (segments 8,
  42 and 95 are 27 %, 22 % and 12 % of it), which is F-04. So two of the five failures are rule defects (F-01, F-02) and the rest
  is a model-form question.

## Misfits

| ID | What | Evidence | Disposition | Owner |
|----|------|----------|-------------|-------|
| F-01 | The first rest is entered from the 100 % fail-safe: 13 pulses in it, so `compare.startDuty` flags the fan "running before the ramp_up" and scores the recording's start as the first ramp step (0.02) against the replay's real start | `start_duty` 0.08 (limit 0.02) in-sample, 0.07 hold-out; 13 counts in the first 0.23 s of both first rests; replay 0; 07-09's preflight makes this the normal entry | **fixed (07-14)**; 07.1: replay-entry half closed by 07.1-01 (shared replay entry, `measure.ReplayEntry`; 07.1-FINDINGS.md "Dispositions (07.1-03)") | gap plan (`/gsd-plan-phase 7 --gaps`): judge "running" on the tail of the rest (or ignore its first seconds) and/or start the replay from the recording's first state. Not in 07-09..07-12 as written. Done in 07-14: "running" is judged on the tail window of the rest; see "After 07-14"; since 07.1: closed |
| F-02 | Start and stop duty are written `unobservable` (stand-ins 0.10 / 0.05 from the plain-P12 base) although the whole-recording objective clearly prefers other values: the G-IN-01 case. Both thresholds also lie between 11-bit levels (start in (0.0801, 0.0899], stop in (0.0699, 0.0801] of applied duty) | `stop.duty` neighbour 0.07 better by 572 noise variances; `start.duty` lower neighbour better by 611; `stop_duty_rms` 113, `start_duty_rms` 140 | **fix-now**; 07.1: accepted known limit (decision `f02-accept`; the joint probe failed the honesty gate twice; 07.1-FINDINGS.md "Task 1") | 07-11 (G-WR-01/02, G-IN-01, `TestRealStopDuty`). 07-11 as written moves the stop duty; the same move rule must cover `start.duty` (it uses the same `scanFlat`); **resolved 2026-11-15: 07-11 covers both**; since 07.1: closed |
| F-03 | The shipped profile `fans/arctic-p12-pwm-pst.toml` is the plain P12: its `--base` copies a wrong `[datasheet]` block (95.7 m3/h, 1.2 W, ref 1800 rpm) into a fit of the P12 Pro PST LN, and every assumed value (tau 1.0/2.5, coast 6.0, start delay 0.4, noise 20) is far from this fan. The datasheet "stops below 5 %" is not where this fan stops (7-8 %), nor where it starts (8-9 %) | fitted file, "Fan" table | **Phase 8** | a fan file for the ACFAN00343A/350A with its own datasheet block; until then the real fit is not promoted (D-09). `fit` itself is not at fault |
| F-04 | Model form: acceleration is rate-limited, not first order (tau_up 4.9 s is a compromise: about 300 rpm/s just after a start, 30..120 mid-range); the start from rest has a kick (705 rpm at 0.09 against 495 settled) and a first-pulse latency of 0.38..0.48 s against a fitted `start.delay_s` of 0.047; the low end of `curve.up` is flat at 592 for 0.09..0.2 although the fan reads 525..585 there | `steady_up_0.15` 69.99; segments 8, 42, 95 are 61 % of the remaining rms after F-01/F-02; `rms_windowed` 61.7 even with hand-set thresholds | **decimal phase** (model iteration before Phase 8); 07.1: routed to Phase 8 (D-03 necessity check `not necessary`; real `rms_windowed` entry share 0.7 % in-sample, 0.3 % hold-out; 07.1-FINDINGS.md "rms_windowed attribution") | proposed `7.1`; alternative: Phase 8 with a relaxed `rms_windowed` floor, which would hide it; since 07.1: Phase 8 |
| F-05 | The "coast" is a delayed hard cut of the tach: full rate for 0.23 s after the duty drops, then 0 (a stop from 440 rpm cuts at 0.03 s). `coast_tau_s` 0.233 s is the delay in exponential clothing | first rests: 3,4,3,3 counts per 50 ms, then 0 from +0.28 s; 13-14 counts per stop | **accept**; 07.1: accept, closed (07.1-FINDINGS.md "Dispositions (07.1-03)") | fold into F-04's model iteration; 13 counts are 0.05 % of a recording; since 07.1: closed |
| F-06 | The `t90` step set depends on the fan: a step the replay moves by less than `MinStepRPM` (500, set on the plain P12's span) is dropped without a `skipped` entry. The flatter P12 Pro curve loses steps 3 and 8 of the default plan (0.7 to 0.4, 0.6 to 0.3; step 6, 0.5 to 0.2, enters instead) and 4 of 9 hold-out steps | default 6 of 8 steps scored (synthetic Arctic 7), hold-out 5 of 9 (synthetic 9); 35 and 32 metrics against 36 and 36 | **Phase 8** (tolerance and min-step rule); a `skipped` line for dropped steps is a tiny code change that can ride on any gap plan | Phase 8 |
| F-07 | 07-09's preflight settles 2 s at 100 % before reading. This fan needs about 10 s to reach 90 % and 16 s to reach 100 % from a stop, so a preflight right after a stopped fan reads about 930 rpm over its 3 s window (1 s windows 760, 930, 1110) and would be refused against the +/-30 % band of a 1800-2000 rpm base (1260 and up) | start segment: 1 s windows 210, 520, 760, 930, 1110, 1290, 1410 ... 2000 at 16 s | **fix-now** | 07-09: wait for the reading to settle (poll until two windows agree, bounded at 30 s) or default `--preflight-settle` to at least 20 s; state it in the README |
| F-08 | Step dwell of 15 s is marginal for tau about 5 s: after the large steps the tail is still rising (0.2 to 0.6: +30 rpm/s at the end, 1245 against 1280 settled; 0.4 to 0.9: +15 rpm/s) | `t90` tail rates 3 % low on the biggest steps; sweep dwells (steps of 0.1) are settled (last 4 s within +/-8 rpm/s) | **Phase 8** | plan design: steps of at least 25 s for a fan of this speed. The plans were not changed (D-10) |
| F-09 | `rms_windowed` limit 32 rpm and the duty rms limits (40 rpm) are not reachable on a real fan by a fit that gets the thresholds right (61.7 by hand) | see above | **Phase 8** | tolerance pre-registration |
| F-10 | The held-out fit predicts steady speed and step rise on unseen duties within the provisional bands | 19/19 steady, 5/5 `t90` pass | **accept** | informational |

Fix-now: F-01, F-02, F-07. Decimal phase: F-04. Phase 8: F-03, F-06, F-08, F-09. Accept: F-05, F-10.

## Stop-duty data for 07-11 (D-12: G-WR-01/02, G-IN-01)

The first real stop duty, as `fit` reports it (nothing hand-edited):

- `stop.duty` = **0.05**, provenance **`unobservable`** (the stand-in is the base's datasheet 0.05), reason verbatim: "the recording bounds
  stop.duty from one side only: moving it to 0.04 or 0.07 changes the fit objective by 2.2e+03 and 0 noise variances (< 20 on a side)".
- `identifiability` for `stop.duty`: `delta_lo` **+1126.2** (0.04 is worse), `delta_hi` **-572.4** (0.07 is **better**: the clamp to 0 in the reason
  text hides a gain of 572 noise variances). The reason text prints 2.2e+03 for the low side where the list prints 1126: two figures for the same
  neighbour, which 07-11's corrected profile should resolve.
- `start.duty` = 0.10, provenance `unobservable`, reason: "... moving it to 0.07 or 0.1 changes the fit objective by 0 and 1.18e+03 noise
  variances (< 20 on a side)"; `delta_lo` **-610.5** (a lower start is better), `delta_hi` +2713.2.
- What the recordings say directly, on applied (11-bit) duties, in both recordings: ramp down, 0.08012 runs at 440 rpm and 0.06986 has no
  counts after 0.03 s; ramp up, 0.08012 has 0 counts in 6 s and 0.08989 runs (113-114 counts). So **stop in (0.0699, 0.0801], start in
  (0.0801, 0.0899]**, a hysteresis of about 1 % duty. The plan's 0.07 / 0.09 steps land at 0.06986 and 0.08989 after quantisation: a
  threshold compared as `duty >= 0.09` against the applied 0.08989 would be on the wrong side.
- Both candidates' objective values are not exposed by the CLI (`Result.stopGap` is unexported, test-only). 07-11's `TestRealStopDuty` reads
  them from `testdata/real/arctic-p12-default-r1.ndjson` and adds the corrected figures here.
- The Phase 6 premise "a fan that stops has its stop duty observable on the ramp" holds on this fan: the stop is a hard, visible event.
  What failed is the rule, not the data: the one-sided flatness test turns "the neighbour above is much better" into "cannot separate".

### After 07-11 (2026-11-15): the same recording through the corrected rule

`TestRealStopDuty` and `TestRealStartDuty` (`internal/analyze/fit/stopprofile_test.go`) read these from `testdata/real/arctic-p12-default-r1.ndjson` with
`fans/arctic-p12-pwm-pst.toml` as the base (fit wall time 7.2 s before, 9.4 s after; two runs byte-identical). All gaps are the neighbour's whole-recording
objective less the chosen duty's, in noise variances, both at their own profile minima; a negative gap would mean the whole recording prefers the neighbour.

| | 07-08 / before 07-11 | after 07-11 |
|---|---|---|
| Candidate duties | plan steps (0.09, 0.07 ...) compared with the applied duty | the applied duty where the board applied below the plan: ramp-up 0.09 step is **0.08989** (184/2047), ramp-down 0.07 step is **0.06986**; 0.08 stays 0.08 (applied 0.08012 is above it) |
| Fitted `stop.duty` (the fit's own, before any stand-in) | 0.07 | **0.08** (inside the recording's (0.0699, 0.0801]) |
| Fitted `start.duty` | 0.07 (0.07 and 0.08 tie at 789.4, gap 0: both start the replay at the 0.08 step, because the 0.09 step is applied as 0.08989) | **0.08** (grid scan 788.9; the 0.08989 candidate 884.6) |
| Whole-recording gap, stop | 1 run of the neighbour from one simplex: (4113.7 - 2826.1) / 1.178 = 1092, `stop.duty` 0.07 against 0.06 | **+573.7** (0.08 against the neighbour below, 0.06986); no neighbour above (the stop cannot pass the start) |
| Whole-recording gap, start | none (grid scan only) | **+61.8** (0.08 against 0.08989); no neighbour below (the start cannot go under the stop) |
| Provenance written | both `unobservable`, stand-ins 0.05 / 0.10 | both `unobservable`, stand-ins 0.05 / 0.10 (unchanged) |
| Reason | "bounds stop.duty from one side only: moving it to 0.04 or 0.07 changes the fit objective by 2.2e+03 and 0 ..." beside `identifiability` `delta_lo` +1126.2 / `delta_hi` -572.4 | "... moving it to 0.05 or 0.08 changes the fit objective by 1.16e+03 and 0 ..." beside `delta_lo` +1157.2 / `delta_hi` 0: **one point, one set of figures** (stop). Start: "0.08 or 0.11 ... by 0 and 5.2e+03", `delta_lo` 0 / `delta_hi` +5202.4 |
| Move taken | none (the neighbour was never a candidate) | none: no neighbour is better at the fit's own thresholds |

What this says, in order of importance:

1. **The expectations in "Inputs from 07-08 findings" (stop 0.05 -> 0.07 by -572.4, start 0.10 -> a lower neighbour by -610.5) do not hold as stated.** Those deltas are
   one-at-a-time probes from the stand-in state (stop 0.05, start 0.10 after both were flagged unobservable). The fit's own thresholds were 0.07 / 0.07 (now 0.08 / 0.08)
   and from there no neighbour is better. The move branch is therefore not taken on the real recording; it is exercised on synthetic data (Arctic seed 28 moves from 0.06 to
   0.05 on a gap of -31.3, `TestFitMovesAThresholdTheWholeRecordingRejects` puts a stop and a start one step off).
2. **The scan rule no longer decides the real thresholds; the probe clamp does.** Both whole-recording gaps are far above `FlatDelta` (573.7 and 61.8), so the scan rule
   says "separated". The values are still written `unobservable` because `Identify` cannot probe a threshold past the other one: the fit's start and stop are both 0.08, the
   stop cannot go up, the start cannot go down, and a side that was not tested is flat by the conservative rule. The scan rule's defect (F-02) is fixed; the real thresholds
   stay stand-ins until the fit stops putting start on stop.
3. **Why start sits on stop is F-04, not a rule.** The recording starts the fan on the 0.09 step (114 counts) and has none on the 0.08 step, so the direct reading is a start in
   (0.0801, 0.0899]. The model replays a first-order spin-up with `tau_up` 5 s against a rate-limited fan, so a start one step earlier catches the rise up and fits better by 62 noise
   variances. That is the compromise F-04 names; a move rule cannot undo it. Moving `start.duty` below the direct reading would be wrong data, which is why the gap is pinned and the
   provenance is left unobservable.
4. The applied-duty fix matters on its own: with plan-duty candidates no start candidate could land on the 0.09 step at all (0.09 > 0.08989, so the replay did not start the fan there),
   and 0.07 / 0.08 tied. Now the 0.09 step is the candidate 0.08989 and the replay starts there.

## rec_schema decision (RESEARCH Open Question 6, assumption OQ6-REC-SCHEMA)

**Proposal: no bump now; keep rec_schema 1.**

| Candidate addition | Needed by the chain? | Evidence | Proposal |
|--------------------|----------------------|----------|----------|
| ledc bits / max duty in the header | No | all 199 `cmd` duties are exact k/2047; fit and verify work on the applied duty | not added |
| per-sample segment index | No | segments are delimited by `cmd` lines on device time (dwell equal to plan to 0.6 ms), `seq` contiguous, 0 holes | not added |
| device-stamped stock reading | No for fit/verify | the cross-check exists on port 1 only and is not in the recording; 07-09 reports it in `run`'s JSON | not added |
| firmware id, batch, fan label in the header | Not for the chain; **yes for Phase 8 provenance** | today these live in `testdata/real/README.md` and in `run`'s JSON, not in the file | **defer to Phase 8**, as optional header fields with a reader change first |

The reader rejects unknown members (`RejectUnknownMembers`), so any added field is a reader change before it is a writer change; Phase 8 would
then bump to `rec_schema 2` with optional `fw`, `max_duty`, `batch`, `fan`, and keep reading version 1 so these fixtures stay valid (D-11).
Nothing in the first session forces it earlier.

## Plan-timing decision

**Proposal: no timing change in Phase 7.** The unchanged plans produced valid, hole-free recordings and every dwell that the fit reads
(sweeps, ramps, repeat block) is settled or repeatable. What the fan's slow spin-up does to the plans, stated rather than silently fixed:

- Ramp steps (6 s): fine for threshold detection; the tach is dead below the stop and starts within 0.5 s above the start duty. The first
  seven ramp-up steps and the last eight ramp-down steps (duty 0.02..0.08 and 0.07..0) are all at 0 rpm: harmless, but 90 s of the default
  plan.
- Sweep steps of 0.1 duty (15 s) are settled at the end (last 4 s within +/-8 rpm/s). Big steps are not: 0.2 to 0.6 and 0.4 to 0.9 are still
  rising at 15 s (F-08). A step dwell of at least 25 s would be needed for tau about 5 s; the cost is about 1 min per plan. Phase 8 decides.
- The 70 s stop dwell is far longer than needed for a tach that cuts at 0.23 s; the 25 s start dwell reaches full speed at 16 s.
- 07-09's preflight settle of 2 s is too short (F-07).

## Phase 6 open seed items revisited (D-34)

- **W1 / seed 28 / G-WR-01 (stop-duty rule):** on the first real fan the rule's "flat" half is the problem, not its margin: the whole recording prefers the
  neighbour by 572 noise variances and the rule says "cannot separate" (F-02). The synthetic margins (23.3, 44.7, ...) say nothing about this.
- **W2 / seeds 26 and 34 (fan2 curve points at the lowest strict-band sweep point):** same place on the real fan: the only steady miss is the
  lowest `curve.up` points (`steady_up_0.15` 69.99, and 43.5 at 0.12 in the hold-out). On a real fan it is the start kick (F-04), not a sigma tail.
- **W3 (thin mutant margins, rms floor and k not loosened):** the real in-sample `rms_windowed` is 85.7 (32 limit) and 61.7 even with correct thresholds,
  so the floor decides nothing on real data yet; Phase 8 pre-registers the tolerance (F-09).
- **G-WR-03:** confirmed fixed on 11-bit quantised duties (names and set, 35 and 32 metrics).

## D-13 ramp follow-up (1 % stairs against a device ramp primitive)

**Proposal: keep the 1 % stairs; no device ramp primitive.** The real sweep shows no artefact of the stairs: each stair is a device-timed step with
a measured dwell of 6.0000 s (+/-0.6 ms), the tach shows no edge at a stair (the change per step is about 15 rpm, inside the 12.4 rpm noise), and
the start and the stop are found on the stairs at the same applied levels in both recordings. The only structure in the ramp is the fan's own
(start kick, hysteresis), which a device ramp would have too.

## Open items

- Boot fail-safe on hardware: not measured (S4a deferred by the maintainer); the second-boot flash audit with it. MEAS-02's "on boot" clause is met by code path and guards only.
- Dead-link handling of a bare `apiclient.Conn` (07-07 finding): 07-09.
- Ports 2..4 are not populated: their pins are proven as "no count" only; the cross-check exists on port 1 only.
- The fitted `reports/07/arctic-fit.toml` is not promoted: wrong `[datasheet]` block (F-03), two stand-in thresholds (F-02).
- The report (`reports/07/report.html`, verdict FAIL) is the maintainer's review copy; it is git-ignored. Regenerate with the `report` command of the planning notes.

## Maintainer decision

**Date:** 2026-11-15 (07-08 Task 3 checkpoint, `decision`, option `accept`). The maintainer was shown the dispositions table F-01..F-10, the
rec_schema, plan-timing and 1 % stairs proposals and the fixture commit (f518f67), and the recommendation that 07-11 cover `start.duty` as well as
`stop.duty` (F-02). Reply, verbatim:

> Accept

No amendment. Every disposition stands as proposed, with the 07-11 scope recommendation accepted with it. Resolved dispositions:

| ID | Disposition (resolved) | Route |
|----|------------------------|-------|
| F-01 | **fix-now** | new gap plan via `/gsd-plan-phase 7 --gaps` (not in 07-09..07-12 as written) |
| F-02 | **fix-now** | **07-11**, scope widened: the move rule covers `start.duty` as well as `stop.duty`, so the fix stays in one place (`scanFlat`) |
| F-07 | **fix-now** | **07-09**: poll until the preflight reading is settled, or a settle of at least 20 s |
| F-04 | **decimal phase** | model iteration, proposed number `7.1` (inserted with `/gsd-phase`, between Phase 7 and Phase 8) |
| F-05 | **accept** | folded into F-04's model iteration |
| F-10 | **accept** | informational |
| F-03 | **Phase 8** | fan file for the ACFAN00343A/350A with its own datasheet block |
| F-06 | **Phase 8** | tolerance and min-step rule (a `skipped` line for a dropped step may ride on any gap plan) |
| F-08 | **Phase 8** | plan design: step dwell of at least 25 s for a fan this slow |
| F-09 | **Phase 8** | tolerance pre-registration |

Other proposals, all accepted:

- **rec_schema (RESEARCH Open Question 6, OQ6-REC-SCHEMA): stays 1.** No field is added now. Firmware id, batch and fan label as optional header fields are
  deferred to Phase 8 (reader change first, then a bump to `rec_schema 2` that keeps reading version 1, D-11).
- **Plan timings: unchanged in Phase 7.** The two built-in plans stay as they are (D-10); F-08 (longer big-step dwell) is Phase 8's design question.
- **D-13 ramp follow-up: the 1 % stairs stay.** No device ramp primitive, no decimal phase or `/gsd-quick` for one. The D-13 text needs no change.
- **Fixtures: committed uncompressed**, as they are (1.31 MB and 1.24 MB, far under the 5 MB bar; FIXTURE-SIZE stays resolved).

Follow-ups that exist because of this decision (none is created by 07-08 itself):

1. **F-01 gap plan** (`/gsd-plan-phase 7 --gaps`): `compare.startDuty` must not call a fan "running before the ramp_up" on the strength of the first seconds of a rest that was
   entered from the 100 % fail-safe; and/or the replay starts from the recording's first state. Closes the `start_duty` 0.08 / 0.07 failures.
2. **Decimal phase 7.1** (`/gsd-phase` insert, "model iteration"): F-04 (rate-limited acceleration, start kick, first-pulse latency, flat low end of `curve.up`) and F-05
   (the delayed hard cut of the tach).
3. Both are recorded in `.planning/STATE.md` (Pending Todos) and in `deferred-items.md` of this phase.

## Inputs from 07-08 findings

Read by the executors of 07-09 and 07-11 (their PLAN.md files are not edited; this note is the amendment). Where it differs from the plan text, this note wins.

**07-09 (run hardening), F-07 fix-now.** The plan's preflight settles 2 s at 100 % and then reads a 3 s window. On this fan that reads about 930 rpm after a stop
(1 s windows 760, 930, 1110 ... 2000 at 16 s) and would be refused against the +/-30 % band of the 1800-2000 rpm base (1260 and up).

- `preflight` waits for the reading to settle before it takes its window: poll the chosen port's 1 s rpm until two consecutive windows agree (the delta between them within
  the noise of this recording, about 2 x 12.4 rpm, or 2 %), bounded at 30 s, **or** default `--preflight-settle` to at least 20 s. Either satisfies the maintainer's
  disposition; the poll is preferred because it does not charge 20 s to a fan that is already at speed. A run that does not settle inside the bound refuses with
  `measurement_invalid` and the readings.
- State the settle rule and the 16 s spin-up of a stopped fan in the README, and add a test with a fake board whose rpm climbs over 16 s (first window must not be judged).
- The preflight always leaves the fan at 100 % before segment 0, so every real run enters the first rest the way F-01 describes. That is fixed by the gap plan, not
  here; 07-09 must not compensate for it in `run`.
- Unchanged and still open for 07-09: dead-link handling of a bare `apiclient.Conn` (07-07 finding, `deferred-items.md`), the cross-check report in `run`'s JSON.

**07-11 (fit rule), F-02 fix-now, scope widened.** The move rule must cover **both** duty thresholds, because `start.duty` and `stop.duty` use the same `scanFlat`.

- Apply the corrected whole-recording profile (both candidates at their own minima) and the move branch to `start.duty` as well as `stop.duty`; the provenance text for a moved
  value is "the whole recording prefers X" as in the plan. Pin it with `TestScanFlat` for both thresholds, not only the stop.
- `TestRealStopDuty` (the plan's name) also reads the start-duty candidates from `testdata/real/arctic-p12-default-r1.ndjson`; add `TestRealStartDuty` or cover both in one
  table. Expectations from the first fit (`## Stop-duty data for 07-11`): `stop.duty` 0.05 -> neighbour 0.07 better (delta -572.4), `start.duty` 0.10 -> lower neighbour better
  (delta -610.5). Also resolve the two figures printed for one neighbour (the reason text 2.2e+03 against `identifiability` 1126.2).
- The applied (11-bit) duties matter: the recordings put stop in (0.0699, 0.0801] and start in (0.0801, 0.0899]. A candidate that moves to a plan step (0.07, 0.09) is compared against
  the applied 0.06986 / 0.08989 and must land on the right side; do not compare `duty >= 0.09` against an applied 0.08989.
- Record the post-07-11 gaps and provenance for both thresholds in the "Stop-duty data" section of this file ("after 07-11").
- Do not touch `FlatDelta`, the bands, the tolerance or the seeds (plan prohibition stands); a synthetic test that fails because a threshold correctly moved is updated to the rule.

**Not for 07-09..07-12:** F-03, F-06, F-08, F-09 (Phase 8), F-04/F-05 (decimal phase 7.1), F-01 (gap plan).

## Host leg of ANLZ-07 (07-12, 2026-11-15)

The opt-in host leg (`make e2e-meter-recovery`: synthetic Arctic, seed 21, `meter-host.yaml` under `sil up` with ports 2 to 4 unplugged, the real `sil fan-analyze run` with preflight and gap rule on, default plan, then `fit.Run` with the shipped Arctic as base and `fit.CheckRecovery` with the unchanged Phase 6 bands) ran once, 1231 s. The recording was clean (0 holes); spacing p99 |dt - 50 ms| = 4.4 ms. The gate FAILED on three values; all 22 curve points and every other parameter are within band.

| Parameter | Truth | Fitted | Band |
|---|---|---|---|
| `dynamics.coast_tau_s` | 6 | 2.53 | +/-0.9 |
| `start.delay_s` | 0.4 | 0.104 | +/-0.2 |
| `tach.noise_rpm` | 20 | 0 | +/-6 |

**Hypothesis (not confirmed).** `SimCountSensor` (`components/sim_bus/sim_sensor.cpp`) integrates the engine's whole-pulse 50 ms frames piecewise-constant, and the 5 ms host loop samples that count; the sampling aliases against the 50 ms grid. Such a count path would smear the coast tail and the first-pulse latency (coast tau, start delay) and would flatten the pulse jitter the noise estimate is read from (noise 0). The fake-board legs do not go through this path and pass the same bands (TestRecoveryBands, TestRecoveryBandsQuantised).

**Maintainer decision (verbatim): "Gap item + diagnostic (Recommended)".** Its description: record the 3 misses as known. TestMeterRecovery stays as an opt-in diagnostic and the bands stay unchanged. Open a gap item for the host twin's count path (sim_sensor.cpp, frame/sample alignment), to be diagnosed with SIL_E2E_KEEP_DIR. Phase 7 can close.

**How the test carries it.** No band was widened, nothing was tuned (RESEARCH A9, plan prohibition). `TestMeterRecovery` still runs the full `fit.CheckRecovery` and logs every row. The three named misses are logged as `known (gap item)` and do not fail the test; it fails on any other miss, and on a known parameter that gets worse than the recorded error plus its band (`knownRecoveryMisses` and `classifyRecovery` in `e2e/meter_recovery_test.go`, pinned without a board by `TestMeterRecoveryKnownMisses`). A known value back inside its band logs `CLEARED`, the signal to empty the list. The gap item is in `deferred-items.md` ("host-twin count path"). The host leg being opt-in, none of this is in `make check` or the default `make e2e`.

Closing line (07-18, 2026-12-05): the three misses came from the e2e harness (07-15, "Host leg diagnosis (07-15)"), not from the host twin's count path; the harness fix was applied and the leg measured once in 07-16 ("Host leg after the harness fix (07-16)"), and the leg was closed out in 07-18 ("ANLZ-07 close-out (07-18)").

## After 07-14 (F-01, F-06)

Gap plan 07-14 (2026-11-16). `compare.startDuty` now judges "running before the ramp_up" on the tail window of the span before the first
ramp_up (`estimate.Tail`, the existing 5 s `tailNominal`), the same rule for the recording and the replay. The 13 fail-safe pulses of the
first 0.23 s of a first rest lie before that window and no longer count. No tolerance, limit, band, seed or plan changed
(`tolerance.go`, `bands.go`, `plan.go` byte-identical). Same chain as in "Verdicts": fit on the default recording with the shipped Arctic as base,
verify in-sample and as a hold-out, built binary, builtin provisional tolerance.

| Verdict | `start_duty` before (limit 0.02) | `start_duty` after | Failing before | Failing after |
|---------|----------------------------------|--------------------|----------------|---------------|
| in-sample (default recording) | 0.08 | 0.01, pass | 5 of 35 | 4 of 35 |
| hold-out (holdout recording) | 0.07 | 0.01, pass | 4 of 32 | 3 of 32 |

- The measured start is the 0.09 step of the plan (the first ramp_up span with 3 pulses or more), the replay's is the stand-in start 0.10 of the
  fitted file: a difference of 0.01. The remaining failures are the model and rule questions already recorded: in-sample `steady_up_0.15` 66.0 rpm (60),
  `start_duty_rms` 139.9, `stop_duty_rms` 115.7, `rms_windowed` 86.4; hold-out `start_duty_rms` 153.3, `stop_duty_rms` 119.1, `rms_windowed` 90.8 (F-02, F-04, F-09).
- F-06: a `t90` step the replay moves by less than `t90.min_step_rpm` is now listed in `skipped` with the replay's step and the limit, no longer
  dropped silently. In-sample: `t90_step3_0.7_0.4` (427 rpm) and `t90_step8_0.6_0.3` (405 rpm). Hold-out: `t90_step2_0.45_0.8` (375), `t90_step4_0.22_0.6` (465),
  `t90_step7_0.35_0.7` (444), `t90_step9_0.15_0.5` (479), `t90_step10_0.5_0.3` (227). The `min_step_rpm` value is unchanged (500); the rule stays Phase 8's.
  The synthetic true Arctic on the hold-out plan also drops one step (`t90_step10_0.5_0.3`, 360 rpm), which the plan's note had counted as none.
- The gap rule (`measure.CheckGaps`) now treats segment 0 as entered from `measure.EntryDuty` (1.0): a hole in the first 2 s of the first rest is a
  transient violation (the 07-09 note). It only adds violations.
- Not covered: the replay-entry half of F-01, a slow-coast fan still turning at the end of the first rest, whose replay starts from rest. That is 07-15's to judge.

## Host leg diagnosis (07-15)

Gap plan 07-15 (2026-11-16), baseline `plan_head_before` b54ff08b7101a4c31abb777336ef9347344eca0e (HEAD after 07-14). Nothing diagnosed was changed (the git diff gate of the plan is recorded in 07-15-SUMMARY.md).

### Reproduction at the baseline

`SIL_E2E_KEEP_DIR=<scratch> make e2e-meter-recovery` (synthetic Arctic, seed 21, `meter-host.yaml` under `sil up`, ports 2 to 4 unplugged, the real `sil fan-analyze run` with preflight and gap rule, default plan, then `fit.Run` with the shipped Arctic as base and `fit.CheckRecovery`): PASS in 1228 s with the three carried misses reported as known. The run's gap rule (07-14's EntryDuty step into segment 0) did not refuse the recording: no segment-0 transient violation. Recording header `sample_ms` 50 (what `run` delivered), 24100 samples, 0 holes, 102 cmds, duration 1205 s, spacing |dt - 50 ms| p50 331 us, p99 4403 us, max 8719 us. Preflight 1799.8 rpm, settled after 5 s.

| Parameter | Truth | 07-12 (before 07-14) | Baseline run | Band | Within |
|---|---|---|---|---|---|
| `dynamics.coast_tau_s` | 6 | 2.53 | 2.572 | 0.9 | MISS |
| `start.delay_s` | 0.4 | 0.104 | 0.071 | 0.2 | MISS |
| `tach.noise_rpm` | 20 | 0 | 0 | 6 | MISS |
| `dynamics.tau_up_s` / `tau_down_s` | 1 / 2.5 | | 0.994 / 2.448 | 0.15 / 0.375 | ok |
| `start.duty` / `stop.duty` | 0.1 / 0.05 | | 0.1 / 0.06 (measured) | 0.01 | ok |

All 22 curve points are within band. Same three misses as 07-12, run-to-run values differ a little (coast 2.53 to 2.572, delay 0.104 to 0.071: the host leg runs in real time on a loaded shared host). The kept recording was refitted offline (`bin/sil fan-analyze fit <rec> --base fans/arctic-p12-pwm-pst.toml`): coast_tau 2.572, delay 0.071, noise 0, stop 0.06, tau_up 0.994, tau_down 2.448, all `measured`: it reproduces the run log exactly (the fit is deterministic).

### Truth against the host data (`fan-analyze verify <shipped Arctic> <kept recording>`)

The true fan must pass fake-board recordings (TestTrueFanPasses), so a failing metric is a data difference. 1 of 36 metrics fails: `rms_windowed` 75.6 rpm (limit 32, floor 32). `start_duty` 0 (limit 0.02) and `stop_duty` 0 (0.02) pass, `start_latency` 0.4 s (0.5) passes, `start_duty_rms` 26.0 (40) and `stop_duty_rms` 21.2 (40) pass, every `steady_*` and `t90_*` metric passes; one t90 step is skipped (`t90_step6_0.5_0.2`, the replay moves 494 rpm). The report for the start and stop plots (`fan-analyze report ... --fit <rec>`) was rendered to the scratch directory (verdict none, 74.7 kB). So the truth fails only the whole-recording windowed RMS: the host data are not the Arctic's.

### The offline twin (TestRecoveryBandsHostConditions)

Every host-leg condition except the count path on the FakeBoard: shipped Arctic, seed 21, 50 ms samples, 11-bit duty, segment 0 entered from a settled 100 % hold (a 30 s preflight-style hold on the board before `measure.Run`, effect and samples discarded). Same bands (`CheckRecovery`), nothing relaxed. Result (3 min under -race): the twin is RED, with ONE miss, and it is not one of the three host-leg misses:

- full conditions: tau 1.045/2.324/5.961 (true 1/2.5/6), delay 342 ms (400), start 0.1, stop 0.05, noise 21.4 (20): every value is within band, but `stop.duty` is written `unobservable`, not `measured`: "the recording cannot separate stop duty 0.06 from 0.0699 even with tau_down and coast_tau re-fitted to the whole recording: the objective differs by 17.5 noise variances (|gap| < 20)" (FlatDelta 20)
- single-condition variants: 50 ms from rest with exact duty: no miss; 11-bit at 50 ms from rest: no miss; 100 ms exact with the entry from 100 %: the same `stop.duty` miss (gap 14 noise variances). So the one condition that reproduces the miss is the entry from a settled 100 % hold: the fan coasts with tau 6 s through the first 20 s rest and the 0.02..0.06 ramp stairs while the fit's replay starts at rest (the replay-entry half of F-01 that 07-14 left here).

While the twin is red (`hostLegOpen` set) it skips in `make check` with that reason, because its four fits (about 3 min under -race) pushed `internal/analyze/fit` past the default 10 min test timeout on the first attempt (that package already takes about 540 s); `SIL_HOST_TWIN=1 go test -race -run '^TestRecoveryBandsHostConditions$' -v ./internal/analyze/fit/` re-runs it with the variants.

coast_tau, start.delay and noise are recovered by the twin in every variant. The twin therefore does NOT reproduce the three host-leg misses; what it shows is a different, smaller defect of the fit under the host entry condition.

F-04 lead: the real fan fitted start.delay 0.047 against a first pulse 0.38..0.48 s after the cmd. The twin's 50 ms variants fit the delay within band of 0.4 (full conditions 0.342 s), so the fit at 50 ms does not by itself pull a 0.4 s delay down to 0.05. F-04 is therefore not explained by the sample period; the open candidates stay the cmd-time semantics of the device and the real fan itself (not tested here, noted for 7.1).

Side: fit-under-host-conditions

### Residual table of the kept recording (`TestMeterRecordingDiagnosis`)

The truth (shipped Arctic, replayed noise-free as the fit replays it: the fan's ppr and no noise) at 10 ms over the recording's own script from rest at the first cmd, against the host data. `SIL_E2E_DIAG_RECORDING=<kept recording> go test -tags sil_e2e -run '^TestMeterRecordingDiagnosis$' -v ./e2e/`.

| Row | Quantity | Host data | Truth replay | Reading |
|---|---|---|---|---|
| (a) | lag minimising the SSE of 0.5 s count increments | +50 ms (SSE 3712 against 4352 at lag 0, 2409 increments) | | within one frame (50 ms) |
| (b) | first / third pulse after a start from rest, seg 93 (duty 1) | 197 / 349 ms | 597 / 749 ms | host 400 ms EARLIER |
| (b) | seg 42 (sweep_up 0.1) | 445 / 896 ms | 846 / 1295 ms | host 401 ms earlier |
| (b) | seg 9 (ramp_up 0.1001) | 297 / 847 ms | 947 / 1347 ms | host 650 ms earlier |
| (c) | coast seg 94 (100 % to 0, 70 s): pulses, decay tau | 152 pulses, tau 2.43 s | 361 pulses, tau 6.05 s | host decays 2.5 times faster |
| (c) | coast seg 41 (rest, 60 s): pulses | 24 | 56 | -32 |
| (c) | coast seg 86 (ramp_down 0.0498, 6 s): pulses | 16 | 28 | -12 |
| (d) | pooled variance of the 1 s rate residual, 38 spans, 265 dof | 216.9 rpm^2 (sd 14.7); q^2/3 = 300, so less q^2/3 is -83 (sd 0) | | below the pulse quantisation alone; the plant's own noise is 400 rpm^2 |
| (d) | mean residual per steady span | -28 to -17 rpm on the way up, +11 to +25 rpm on the way down | | the host fan has no up/down hysteresis |
| (e) | cmd spacing minus plan dwell, 101 cmds | p50 0.0 ms, p99 4.3 ms, max 4.9 ms | | no dwell drift |
| (e) | cmd offset modulo 100 ms | min 0.0, p50 4.1, max 6.6 ms; last cmd +1190.004 s against 1190.000 s | | no drift |
| (f) | segment 0 (rest 20 s), last second | 0 rpm | 0 rpm (starts at rest) | |
| (g) | SSE of 0.5 s increments with the truth changed | truth 4352; coast_tau = tau_down 3012; start.delay 0 and coast_tau = tau_down 2878; plus down curve = up curve 2993 | | the host data follow a fan with no start delay and a coast tau equal to tau_down |

The first 20 s of the recording are a clean coast from the preflight's 100 % hold (the replay cannot show them, it starts at rest). The host rates per second are 1440, 960, 630, 450, 300, 180, 121, 89, 60 rpm. That is exp(-t/2.5) from 1800 rpm (1474, 988, 662, 444, 298, 199, 134, 90, 60), not exp(-t/6) (1656, 1402, 1187, 1004, 850, 720, 609, 516, 437): the instance's plant coasts with tau 2.5 s from the first second, before any plan segment. Segment-0 refusal or entry hole from `run`'s gap rule: none.

### Diagnosis: the host instance is not running the schema 2 Arctic

The residuals do not look like a count-path artifact: (a) is within a frame, (e) shows no timing drift, and a smoothing of at most 50 ms cannot turn a 6 s coast into a 2.5 s one or move a first pulse 400 ms earlier than the cmd. They look like a different plant: no start delay (first pulse 400 ms early; fitted delay 0.071 s, about the frame lag), coast tau equal to tau_down (2.43 to 2.57 s), no tach noise and no pulse quantisation (variance below q^2/3), no up/down hysteresis. That is what the byte-for-byte v0.1.0 flat Arctic (`testdata/fans-v0.1.0/arctic-p12-pwm-pst.toml`: min_duty, start_duty, tau_up, tau_down, no delay, no coast tau, no curves, no `[tach]`, so an ideal tach whose bus frame is the shaft rpm) gives.

Cause: `e2e/harness_test.go` `newEnv` pins every e2e instance to `SIL_FAN_DIR=testdata/fans-v0.1.0` (D-02: the exact-rpm tests compare against v0.1.0 numbers), and a test that wants the embedded schema 2 library must append `SIL_FAN_DIR=` as `TestLibraryV2` does. `meterUp` (`e2e/meter_test.go`) does not, so `sil up` plugs the v0.1.0 Arctic into port 1 while `TestMeterRecovery` judges the fit against the schema 2 Arctic (`fans/arctic-p12-pwm-pst.toml`). The three misses are the three schema 2 values the v0.1.0 fixture lacks: coast_tau (v0.1.0: tau_down 2.5, fitted 2.57), start delay (0, fitted 0.07) and tach noise (0, fitted 0). The fit is right; the truth in the test is wrong.

Confirmed, not only inferred: `TestMeterCountPathProbe` with a temporary `env.Extra = append(env.Extra, "SIL_FAN_DIR=")` in `meterUp` (restored with `git checkout -- e2e/meter_test.go`, not committed), the committed meter-host.yaml (loop_interval 5 ms), seed 21, the 125 s probe plan (recording kept as `meter-probe.ndjson` in the scratch directory):

| Row | Embedded Arctic on the host instance | Truth replay | Reading |
|---|---|---|---|
| (a) lag | +80 ms | | read with the entry caveat in (f) |
| (b) start, seg 1 (duty 1) | first 547 ms, third 748 ms (3 pulses in the second before: still turning) | 647 / 798 ms | within the frame once the entry coast is taken into account |
| (c) coast, seg 2 (100 % to 0, 60 s) | 386 pulses, tau 6.28 s | 360 pulses, tau 6.07 s | the schema 2 coast tau is there |
| (d) steady spans | sd 27.3 rpm at 100 %, 11.6 rpm at 0.5 (7 residuals); the first span is the entry coast (mean +139 rpm against the replay's rest) | | the noise is back (plant 20 rpm plus pulse quantisation gives sd 26) |
| (e) cmd spacing minus dwell | p99 2.3 ms, max 2.6 ms | | no drift |
| (g) what-if SSE | truth 5474; coast_tau = tau_down 6848; plus start.delay 0 7005 | | the data now prefer the schema 2 truth |
| (f) segment 0 last second | 90 rpm | 0 rpm | the entry coast the replay cannot reproduce |

With the right fan the host data match the truth replay: start within one frame, the truth's coast pulses and tau, noise present, no timing drift. The loop-interval and sample-period probes of Task 2 step (2) were not run: they belong to `Side: host-data-path`, and the count path is not where the misses come from.

**The 07-12 hypothesis (SimCountSensor integrating the 50 ms frames piecewise-constant and aliasing against the host loop) is REJECTED:** (a) and (e) show no aliasing or drift, and the corrected-fan probe shows the count path reproducing the truth's start and coast at 50 ms frames and a 5 ms loop.

What the corrected leg will still meet: the twin's one miss. The entry from a settled 100 % hold makes `stop.duty` unobservable by 2.5 noise variances at 50 ms with 11-bit duty (6 at 100 ms exact). It lies in the fit under the host entry condition and is independent of the count path; (f) of the probe shows it directly (90 rpm of coast at the end of the 20 s first rest against a replay at rest).

### Decision rule outcome

The twin is red, so `Side` is fit-under-host-conditions and the Branch is read from row 1: C, or D when the proposed fix needs a model, engine, bus-channel, band, tolerance or plan change. Proposed fixes, for the maintainer (nothing applied: P-09, P-10):

1. Host-leg misses (a harness fix, not one of the fix branches): `meterUp` appends `SIL_FAN_DIR=` to `env.Extra` so the instance runs the embedded schema 2 Arctic. No firmware, sim-layer, fit, verdict, replay, engine, model, band, tolerance or plan change. It retires the 07-12 gap item: 07-16 would empty `knownRecoveryMisses` behind its own green host-leg run.
2. The twin's miss (the C fix): start the fit's replay from the recording's first state instead of from rest (F-01's second option), reading `measure.EntryDuty` (07-14), so the first rest coasts in the replay as it does in the data. That changes what the committed real recordings fit to (TestRealStopDuty and TestRealStartDuty pins, F-04's start.delay reading, the `stop_duty` and `start_duty` verdicts of 07-14) and is the maintainer's call (P-10). Not tried: an experiment touches fit and replay, which this plan must not change.

Branch: C (row 1): the twin is red under the host conditions (entry from a settled 100 % hold, stop.duty unobservable); the three host-leg misses have a separate cause (the e2e harness runs the v0.1.0 fan, fix 1), so the corrected host leg is expected to meet the twin's miss as well, and its fit-side fix (2) changes real-recording fits and needs the maintainer.

### Maintainer decision on Branch C (2026-11-16)

Both proposed fixes, with 07-16 replanned around them (`/gsd-plan-phase 07 --gaps`): (1) the harness fix, `meterUp` appends `SIL_FAN_DIR=` so the host instance runs the embedded schema 2 Arctic; (2) the C fix, the fit's replay starts from the recording's first state (`measure.EntryDuty`) instead of from rest, with the real-recording pins (TestRealStopDuty, TestRealStartDuty, F-04's start.delay reading, 07-14's stop_duty/start_duty verdicts) re-pinned on the changed fit. Target: host leg green with an empty `knownRecoveryMisses` on unchanged bands, tolerance and plan. The existing 07-16-PLAN.md (written for Branch A/B) is superseded by the replan and must not be executed as is.

**Reorder (2026-11-16, maintainer: "Umplanen, messen, entscheiden"; forensics report `.planning/forensics/report-20261116-2330.md`).** The order of the two fixes is reversed and the second is made conditional: 07-16 applies the harness fix alone (fix 1) with a guard on the instance's fan file, measures the host leg once and stops at a checkpoint with the measured rows; the fit change (fix 2: replay entry from `measure.EntryDuty`, re-pinning the real-recording tests) is 07-17, parked, and runs only if the maintainer chooses it at that checkpoint, otherwise it goes to Phase 7.1 on its own merits; the close-out is 07-18. That the corrected leg still misses `stop.duty` is the twin's prediction, not a measurement, and the target above is measured before it is assumed.

## Host leg after the harness fix (07-16)

Gap plan 07-16 (2026-11-16), baseline `plan_head_before` e5b46bb7400edaa126171349faaf309283d094e1. Commit A (the harness fix and the guard) is a19635d. One `SIL_E2E_KEEP_DIR=<scratch> make e2e-meter-recovery` run on that tree, measured once and not repeated (P-17). No band, tolerance, FlatDelta, plan, fit, replay, engine, model or firmware change.

### Truth side

The run's own log line: `truth side: port 1 runs arctic-p12-pwm-pst, schema 2, sil fans entry equals fans/arctic-p12-pwm-pst.toml; sim.seed 21`. Measured commit: a19635dabe8e95226de51da17960e617c3a1258b (HEAD of the run, clean tree for e2e/ internal/ Makefile). The guard (`meterFanMismatch`) reads the instance's own `sil status` (`ports[0].fan`) and `sil fans -i` entry, requires schema 2 and compares the whole entry with `control.NewFanInfo` of `fans/arctic-p12-pwm-pst.toml`, the file the test fits and judges against. Limit: `sil fans` exposes no hash and no model numbers. `TestMeterFanGuard` brings up an instance on newEnv's v0.1.0 pin and the guard refuses it with "schema 1, want 2". All four host contract tests (TestMeterHostRun, TestMeterContract, TestMeterHostFailsafe, TestMeterStrayConnection) pass on the schema 2 fan, `e2e/harness_test.go` is unchanged.

### Run

| | 07-16 | 07-15 baseline (v0.1.0 fan) |
|---|---|---|
| test time | 1228.8 s (run 1213.5 s, fit 10.3 s, 2423 evaluations, objective 6719, 0 warnings) | 1228 s |
| recording | sample_ms 50, 24100 samples, 0 holes, 102 segments, duration 1205 s | 24100 samples, 0 holes, 102 cmds, 1205 s |
| spacing, deviation of dt from 50 ms | p50 298 us, p99 4396 us, max 4849 us | p50 331 us, p99 4403 us, max 8719 us |
| preflight | 1789.1 rpm, band 1260..2340, settled after 5 s, other ports 0 | 1799.8 rpm, settled after 5 s |
| gaps | fraction 0, holes 0, longest 0 s, missing 0 | no segment-0 violation |
| firmware | host-2026.10.1 | |

### Recovery rows

All 32 rows the run logged, in the log's order. Provenance is read from the offline refit of the kept recording (`sil fan-analyze fit`, `values[].kind`; the refit reproduces the run's tau_up 1.084, tau_down 2.768, coast_tau 5.99, delay 0.394, noise 25.9, start 0.1 to the printed digits, stop.duty unobservable); a curve point carries the kind of `curve.up` or `curve.down`.

| Path | Truth | Fitted | Band | Within | Provenance (refit of the kept recording) |
|---|---|---|---|---|---|
| `dynamics.tau_up_s` | 1 | 1.084 | 0.15 | ok | measured |
| `dynamics.tau_down_s` | 2.5 | 2.768 | 0.375 | ok | measured |
| `dynamics.coast_tau_s` | 6 | 5.99 | 0.9 | ok | measured |
| `start.delay_s` | 0.4 | 0.394 | 0.2 | ok | measured |
| `start.duty` | 0.1 | 0.1 | 0.01 | ok | measured |
| `stop.duty` | 0.05 | 0.05 | 0.01 | MISS: provenance unobservable, want measured | unobservable (gap 15.5 noise variances against FlatDelta 20; written as the base's 0.05) |
| `tach.noise_rpm` | 20 | 25.9 | 6 | ok | measured |
| `curve.up@0.1` | 300 | 288 | 60 | ok | measured |
| `curve.up@0.15` | 390 | 402 | 30 | ok | measured |
| `curve.up@0.2` | 480 | 474 | 30 | ok | measured |
| `curve.up@0.3` | 650 | 630 | 30 | ok | measured |
| `curve.up@0.4` | 820 | 827 | 30 | ok | measured |
| `curve.up@0.5` | 985 | 984 | 30 | ok | measured |
| `curve.up@0.6` | 1150 | 1158 | 34.5 | ok | measured |
| `curve.up@0.7` | 1315 | 1326 | 39.45 | ok | measured |
| `curve.up@0.8` | 1480 | 1488 | 44.4 | ok | measured |
| `curve.up@0.9` | 1640 | 1639 | 49.2 | ok | measured |
| `curve.up@1` | 1800 | 1800 | 54 | ok | measured |
| `curve.down@0.07` | 232 | 240 | 30 | ok | measured |
| `curve.down@0.08` | 248 | 250 | 30 | ok | measured |
| `curve.down@0.09` | 264 | 260 | 60 | ok | measured |
| `curve.down@0.1` | 280 | 271 | 60 | ok | measured |
| `curve.down@0.15` | 365 | 342 | 30 | ok | measured |
| `curve.down@0.2` | 450 | 444 | 30 | ok | measured |
| `curve.down@0.3` | 615 | 630 | 30 | ok | measured |
| `curve.down@0.4` | 780 | 805 | 30 | ok | measured |
| `curve.down@0.5` | 940 | 918 | 30 | ok | measured |
| `curve.down@0.6` | 1100 | 1105 | 33 | ok | measured |
| `curve.down@0.7` | 1270 | 1283 | 38.1 | ok | measured |
| `curve.down@0.8` | 1440 | 1458 | 43.2 | ok | measured |
| `curve.down@0.9` | 1620 | 1626 | 48.6 | ok | measured |
| `curve.down@1` | 1800 | 1799 | 54 | ok | measured |

Nine judged paths by kind: stop.duty unobservable; start.duty, start.delay_s, dynamics.tau_up_s, dynamics.tau_down_s, dynamics.coast_tau_s, curve.up, curve.down, tach.noise_rpm measured. The fit's summary line: measured 8, copied 4, unobservable 1. 31 of 32 rows are within their band; the one MISS is the provenance of `stop.duty`, its value 0.05 is the base's (an unobservable value is written as the base's number, and the base is the truth here).

### Former known misses

| Path | Truth | 07-12 | 07-15 baseline | 07-16 | Band | Logged by the run |
|---|---|---|---|---|---|---|
| `dynamics.coast_tau_s` | 6 | 2.53 | 2.572 | 5.99 | 0.9 | CLEARED |
| `start.delay_s` | 0.4 | 0.104 | 0.071 | 0.394 | 0.2 | CLEARED |
| `tach.noise_rpm` | 20 | 0 | 0 | 25.9 | 6 | CLEARED |

The 07-15 diagnosis held: the three misses came from the instance running the v0.1.0 flat fan.

### stop.duty

Row: truth 0.05, fitted 0.05 (the base's value), band 0.01, MISS, provenance `unobservable`, test message "provenance "unobservable", want measured: the default plan observes the stop (SC3)". The fit's reason: "the recording cannot separate stop duty 0.06 from 0.06985832926233512 even with tau_down and coast_tau re-fitted to the whole recording: the objective differs by 15.5 noise variances (|gap| < 20)". Identifiability entry of stop.duty: delta_lo 62.45, delta_hi 188.34, flat true.

Against the twin's prediction of 07-15 (unobservable, gap 17.5 against FlatDelta 20): the prediction held. The measured host leg writes `stop.duty` unobservable with a gap of 15.5 (the twin's 17.5). This run measures the symptom, not its cause: that the cause is the entry from the settled 100 % hold (the fit's replay starts at rest) is the twin's reading and is not isolated here.

### Truth verdict on the host recording

`fan-analyze verify fans/arctic-p12-pwm-pst.toml <kept recording>` exits 1 (tolerance_exceeded, 2 of 36 metrics exceed their limit; builtin provisional tolerance). Failing: `start_duty` 0.08 (limit 0.02) and `rms_windowed` 93.49 rpm (limit 35.24, floor 32). Passing: `stop_duty` 0 (0.02), `start_latency` 0.0999 s (0.5), `start_duty_rms` 27.07 (40), `stop_duty_rms` 27.22 (40); one t90 step skipped (`t90_step6_0.5_0.2`, the replay moves 495 rpm). 07-15 baseline on the v0.1.0 fan: 1 of 36 failing, `rms_windowed` 75.6, `start_duty` 0, `stop_duty` 0, `start_latency` 0.4. So on the corrected fan the true Arctic fails one more metric (`start_duty` 0.08) and a larger `rms_windowed`. This is the evidence for the F-01 replay-entry question whichever way the maintainer decides.

### Known list

Cleared and removed from `knownRecoveryMisses`: `dynamics.coast_tau_s`, `start.delay_s`, `tach.noise_rpm`. Remaining: none, the list is empty (the type and `classifyRecovery` are kept, byte-identical). Misses not on the list: `stop.duty` (provenance unobservable). It is not added (P-14): the opt-in TestMeterRecovery fails on it until the maintainer decides.

Outcome (07-16): residual: stop.duty

### Maintainer decision on the measured host leg (07-16)

Date of the reply: 2026-12-05. Reply, verbatim: `Carry`

Decision (07-16): carry

## ANLZ-07 close-out (07-18)

Date: 2026-12-05. Plan 07-18, baseline `plan_head_before` eaac3db8dbc86dc8c5b66037c4558cfc81a264ff (HEAD when the plan started).

**Decision followed.** `Decision (07-16): carry` (reply `Carry` of 2026-12-05; no `ANLZ-07 tick (07-16): no` line, so the tick stands). Measured outcome it rests on: `Outcome (07-16): residual: stop.duty`. Only the `carry` branch of 07-18 was done.

**State of the host leg after the decision.**
- `knownRecoveryMisses` in `e2e/meter_recovery_test.go` holds one entry, `stop.duty` with the fitted value of the 07-16 run (0.05, the base's number; truth 0.05, band 0.01). The cause on record is "### stop.duty" of 07-16: provenance `unobservable`, the whole-recording gap between stop duty 0.06 and 0.0699 is 15.5 noise variances against FlatDelta 20. Owner: Phase 7.1, the replay-entry half of F-01. The list's comment carries cause, owner and the decision date. No entry 07-16 left was altered (it left none).
- Every other row of the 07-16 table is within its band with provenance `measured` (31 of 32 rows), including the three former known misses (`dynamics.coast_tau_s` 5.99, `start.delay_s` 0.394, `tach.noise_rpm` 25.9).
- Not measured although inside its band: none. The Outcome line lists `stop.duty` only, and the refit of the kept recording reads the other eight judged paths as `measured`. The list cannot express such a path; `fit.ProvenanceRows` of the parked 07-17 would assert it per path.
- The subtest "carried list of 07-18" of `TestMeterRecoveryKnownMisses` replays the measured rows (the missed `stop.duty` row and rows within band) through `classifyRecovery` against the committed list: one known, none unexpected, none cleared. It failed first against the empty list (RED, `stop.duty` unexpected) and passes with the entry.
- The host leg was NOT run again. Nothing was measured in 07-18 beyond that classification; the evidence of the leg is the one run of 07-16. Gate: `GOFLAGS=-p=1 make check` exit 0 (22:17:02Z to 22:31:02Z) on the tree of the code commit `d171a52`.
- No band, FlatDelta, tolerance, seed, plan, fit, replay, compare, engine, model, firmware or `internal/` file changed; `git diff eaac3db -- internal/` is empty.

**What went to Phase 7.1.** The replay-entry half of F-01 (see below), with the parked `07-17-PLAN.md` (`status: superseded`, never executed, not edited by this plan) as its starting point. Also still open there: F-04 and F-05 (decimal phase 7.1 as before). The forced-proceed BLOCKER (KindMeasured per judged path) is narrowed: measured provenance of the nine judged paths was read from the refit of the one measured run (07-16) and is on record per path, but no test asserts it; the test (`fit.ProvenanceRows`) is part of the parked 07-17 and moves with the replay-entry half to Phase 7.1.

### F-01 status after the close-out

The replay-entry half of F-01 is OPEN. Fit, verify and report all start a running-entry recording from rest, as before; nothing replays the entry from `measure.EntryDuty`. The fit side is what makes `stop.duty` hard to observe on the host leg (the fan coasts from the preflight's 100 % hold through the first rest while the fit's replay starts at rest; this is the twin's reading, not isolated by the run). The verify side is `compare.startDuty` on a fan still turning at the end of the first rest.

Evidence, the truth on the host recording (`fan-analyze verify fans/arctic-p12-pwm-pst.toml <kept recording>` of 07-16, "### Truth verdict on the host recording"): exit 1, 2 of 36 metrics exceed their limit. `start_duty` 0.08 fails (limit 0.02); `stop_duty` 0 passes (limit 0.02); `rms_windowed` 93.49 rpm fails (limit 35.24). Against the 07-15 baseline on the v0.1.0 fan (1 of 36, `start_duty` 0, `stop_duty` 0) the true Arctic fails one more metric on the corrected fan. Owner: Phase 7.1; to be judged on real recordings. The parked 07-17 holds the worked-out fit change with its real-recording gates.

Update (07.1): the replay-entry half is closed. 07.1-01 added one shared entry (`measure.ReplayEntry`, `replay.Options.Entry`) that fit, verify and report all use, and on the offline twin the carried `stop.duty` miss is gone (objective 6436 to 1184, `stop.duty` 0.06 measured, nine judged paths measured, `twinKnown` empty). 07.1-02 measured the host leg once on that code: 32 of 32 rows in band, `stop.duty` measured, truth verdict exit 0, `start_duty` skipped (`the fan is running before the ramp_up`). After the bench measurement of 07.1-04 the default plan rests 60 s first, so `start_duty` is scored and passes; the host leg on that final code carries one named miss (`tach.noise_rpm`, owner Phase 8) and two t90 truth misses routed with F-09. The F-02 residual on the real recordings is an accepted known limit. Sources: 07.1-FINDINGS.md "Shared replay entry (07.1-01)", "Host leg after the shared entry (07.1-02)", "Maintainer-directed changes after the bench measurement (07.1-04)", "Dispositions (07.1-03)". The text above stays as written (history).
