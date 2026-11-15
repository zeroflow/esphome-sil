# Phase 7 findings (SC2, D-11)

What the first real fan recordings show, through the whole Phase 6 chain (`run`, `fit`, `verify`, `report`), written
down before the hardening plans (07-09..07-12) build on it. Dispositions are **proposals** until the maintainer
confirms them at the 07-08 Task 3 checkpoint (see "Maintainer decision" at the end). This file names no device
address, key, SSID or MAC.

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

<!-- gsd:write-continue -->
