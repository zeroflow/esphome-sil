# Phase 7 spikes (MEAS-01)

Record of the bench spikes S0..S6 on the real Rev 4.0 board. Every pass criterion is inclusive at its limit
(`<=` / `>=`): a value exactly at a limit passes and one step beyond fails. Raw numbers come from the
bench-gated tests in `internal/analyze/measure/bench_spike_test.go` (`SIL_BENCH_OUT/<spike>.json`, kept
outside the repository). This file names no device address, key, SSID or MAC.

## Environment

| Item | Value |
|------|-------|
| Board id | `wifi-fancontroller-rev4.0b` (Rev 4.0 B-sample, ESP32-C6-MINI-1-N4, 4 MB flash) |
| Firmware | `analyze/firmware` as built by `make analyze-firmware` with real secrets, 2026-11-15; `firmware.factory.bin` sha256 `da5a0651c3367f456715db797bbea35ec2e2b8d2b45c352d6a66bfe18c10cde5`, `firmware.ota.bin` sha256 `c2b39c78618d99acb65940130841b05e0925482165f54bd5e51c6ca978c4fd3a` |
| Firmware info text | `proto=1`, `fw=c6-2026.10.1`, `max_duty=2047`, `ports=4`, boot defaults `sample_ms=100`, `batch=5` |
| ESPHome (DeviceInfo) | 2026.10.1 |
| Flashes | 1 (OTA over the network, board accepted without a password, as the firmware then on the board allowed; the measuring firmware itself needs the OTA password from now on). No second flash. |
| Fan | one on port 1 only: SKU **ACFAN00350A, ARCTIC P12 Pro PST** (low-noise variant, 5-pack), stated by the maintainer after the plan was written. The plan anticipated ACFAN00120A / ACFAN00170A (plain P12 PWM PST); this SKU is neither. |
| Network | the board and this host on the IoT Wi-Fi, no other native API client attached (Home Assistant disconnected) |

### Deviation: the fan is not the one the plan assumed

The S0 band 1530..2070 rpm (1800 rpm +/- 15 %) and RESEARCH A1 come from the plain Arctic P12 datasheet. The
P12 Pro PST is a different fan with its own maximum speed and curve. The band is **not** widened or changed:
S0 is judged against it as written, and the consequence for what S0 proves is stated in the S0 row.

## Results

| Spike | Verdict | Route taken | One line |
|-------|---------|-------------|----------|
| S0 | pass | none | port 1 at 100 % reads 2018.3 rpm, ports 2-4 count 0; the band is the plain P12's, the fan is a P12 Pro (see S0) |
| S1 | pass | none | PCNT vs stock ISR within 0.012 % idle and 0.006 % under load; no crosstalk; load windows within 1.17 pulses |
| S2 | pass | none | 5 of 7 pairs meet all four criteria; chosen 50 ms x 10; run defaults changed to match |
| S3 | pass | none | cold build 365 s, offline rebuild 5 s |
| S4 | fail (S4b) | R-S4-FAILSAFE, waiting for the maintainer | kill -9: firmware fail-safe in 87 ms and applied level at max after 13 ms, but the fan needs 10.0 s to reach 90 % (limit 3 s); S4a, c, d, stray and audit not yet run |
| S5 | pass | none | 11-bit ledc, 25000 Hz, go k equals Quantise(d, 2047) at all six duties |
| S6 | pass | none | switch spacing 999980..1000323 us, host-to-effect p99 18.5 ms |

No spike missed a criterion, so no route (R-S0-PINS, R-S0-PPR, R-S5-LEDC, R-S6-TIMER, R-S1-*, R-S2-RATE) was taken and no maintainer choice was needed.

## S0: pin table and tach convention

**Question.** Is the B-sample pin table (`hardware-rev-4.0a.yaml`: ledc GPIO1/0/7/6, tach GPIO18/14/20/19) right for this
board, and is the tach 2 pulses per revolution (RESEARCH A1, D-07 / A11: 30 rpm per pulse in a 1 s window)?

**Procedure.** `TestBenchSpikeS0`: X, then `Q,0,1,1,45000` (port 1 at 100 % for 45 s), the first 10 s discarded, 30 s measured on device
time (cumulative counts interpolated at the window edges); rpm = delta counts / delta t x 60 / 2. Stock reading of port 1 averaged over
the same window (host-timed, a mean only).

**Criteria (inclusive).** counts on ports 2, 3, 4 exactly 0; port 1 rpm 1530..2070; stock reading of port 1 mean within the same band; no `err` event.

| Measured | Limit | Verdict |
|----------|-------|---------|
| port 1 count delta over the 30 s window: 2018.3 pulses (67.3 pulses/s) | recorded | |
| port 1 rpm from PCNT counts (ppr 2): **2018.3** | 1530..2070 | pass |
| ports 2, 3, 4 count delta: **0, 0, 0** | = 0 | pass |
| Stock Fan 1 Speed mean (30 readings, 1 s window, ISR counting, `multiply: 0.5`): **2018.0** | 1530..2070 | pass |
| PCNT vs stock difference: 0.3 rpm (0.015 %) | informational (S1 holds the 1 % limit) | |
| `err` events: 0; monotonic violations of seq, time and counts: 0 | 0 | pass |

**Verdict: pass** against the criteria as written.

**What S0 proves, and what it does not.** The pin table is proven for the tach side of port 1 (counts on GPIO18 only, nothing on 14/20/19)
and for the ledc side of port 1 (the fan at 100 % reads 2018 rpm; S1 and S5 exercise the duty path). Ports 2..4 were not populated, so
their pins are proven only as "no count", not as "counts at the right pin". The convention ppr 2 and A11 are consistent: PCNT counts and the stock
ISR channel (which carries the same 30 rpm per pulse assumption through `multiply: 0.5`) agree to 0.015 %, so the two counting mechanisms see the
same pulses. Whether 2 pulses per revolution is the **fan's** true ppr cannot be settled from a band built for the plain P12: the number 2018 rpm is
inside 1530..2070 only by that band, and the P12 Pro's rated maximum speed was not read from its label or datasheet here. If the Pro's maximum were
about twice or half of 2018 rpm, ppr would be 1 or 4; the maintainer confirms the rated speed of ACFAN00350A (the label or the Arctic datasheet) before
07-08 reads this value as the fan's true speed. The route R-S0-PPR is not triggered by the data.

**Datasheet confirmation (maintainer, after 07-06).** The fan is the ARCTIC P12 Pro PST LN; ACFAN00350A is the 5-pack and ACFAN00343A the single fan's datasheet page. Datasheet: 450-2000 rpm, 2 pulses per revolution (the maintainer says that is standard), a 0 dB mode in which the fan stops below 5 % duty, start voltage 3.3 V, 0.11 A at 12 V. The measured 2018 rpm at 100 % matches the rated 2000 rpm, so 2 PPR is confirmed as the fan's own value and the route R-S0-PPR does not apply: the open item above is closed. Below 5 % duty a reading of 0 rpm is the fan's designed stop, not a tach fault. The S4 tests hold 20 % and are not affected.

**Decision.** The 07-04 pins decision stands (`pins:rev40a-b-sample`). No firmware change.

## S1: count fidelity under Wi-Fi load and PWM crosstalk

**Question.** Do the PCNT counts and the independent stock ISR channel agree on one pad idle and under Wi-Fi load (RESEARCH A8), do per-window counts stay stable under load, and does an unplugged port or PWM on the other ports leak counts (D-16 cross-check, crosstalk)?

**Procedure.** `TestBenchSpikeS1` (about 10.4 min). Port 1 at 100 % first runs 15 s to full speed. (a) port 1 at 1.0 for 120 s idle; (b) the same 120 s with the S1 load; (c) port 2 (empty) at 0, 0.2, 0.5, 0.8, 1.0 for 30 s each (5 s settling, 25 s measured) with port 1 at 100 % (every port not in the segment sits at max), then port 1 at 0.2, 0.5, 0.8 for 30 s each with ports 2-4 watched; (d) port 1 at 0.2 and 0.5 for 60 s each (10 s settling, 50 s measured). Counts are cumulative device counts interpolated at the window edges; the stock channel is the mean of its 1 s readings in the window (host-timed).

**Load.** Three extra native API clients subscribed to the states and draining them. The ping flood (`ping -i 0.2 -s 1400`) was **not applied**: this user may not send ICMP (no raw-socket capability, `ping_group_range` closes the unprivileged path). Deviation from the plan's load (Rule 3, environment); the extra subscribers are what multiplies the board's encode and transmit work, and S2 uses the same load. The three clients were closed before the test ended (no subscriber but the test's own is left).

**Criteria (inclusive).** (a)(b) PCNT and stock mean rpm within 1 %; (b) each 10 s PCNT window under load within max(2 pulses, 3 SE) of the idle mean, with SE of one window taken as the standard deviation of the twelve idle window counts (the plan does not define SE; this reading is the stricter one, since a standard error of the mean would be smaller); no negative step in seq, device time or any count anywhere; (c) counts exactly 0 on the empty port and on ports 2-4 while port 1 runs, at every duty; (d) PCNT vs stock within 1 %; every stock sensor the session found delivers readings.

| Measured | Limit | Verdict |
|----------|-------|---------|
| (a) idle 120 s: PCNT **2009.50** rpm, stock **2009.25** rpm (120 readings), difference **0.012 %** | <= 1 % | pass |
| (b) load 120 s: PCNT **2011.12** rpm, stock **2011.25** rpm (120 readings), difference **0.006 %** | <= 1 % | pass |
| idle 10 s windows: mean **669.83** pulses, SD **0.51** (range 668.99..670.83) | recorded | |
| load 10 s windows: 670.00..671.00; worst deviation from the idle mean **1.17** pulses | <= max(2, 3 x 0.51) = **2.00** | pass |
| ports 2-4 count delta during (a), (b): 0, 0, 0 (both) | = 0 | pass |
| (c) empty port 2 at 0 / 0.2 / 0.5 / 0.8 / 1.0, 25 s each: count delta on ports 2, 3, 4 = **0, 0, 0** at all five duties; port 1 (at 100 %) counted 1676..1678 per window (2011.7..2013.6 rpm) | = 0 | pass |
| (c) port 1 at 0.2 / 0.5 / 0.8, 25 s each: count delta on ports 2, 3, 4 = **0, 0, 0**; port 1 684.6 / 1052.8 / 1598.7 rpm (the 5 s settling is short: PCNT vs stock 0.62 / 0.42 / 0.09 %, informational) | = 0 | pass |
| (d) port 1 at 0.2: PCNT **624.5**, stock **624.0** rpm (50 readings), difference **0.080 %** | <= 1 % | pass |
| (d) port 1 at 0.5: PCNT **1109.4**, stock **1108.8** rpm (50 readings), difference **0.054 %** | <= 1 % | pass |
| negative count/time/seq steps over 6250 records | 0 | pass (0) |
| stock channels delivering readings | every stock sensor found | pass (port 1: 625 readings; the 07-04 layout has the stock channel on port 1 only) |

**Verdict: pass.** RESEARCH A8 holds on the C6: the stock ISR channel and the PCNT unit share the pad at runtime and agree to better than 0.1 % when the fan is settled. The empty port reads 0 counts at every duty and no count leaks to ports 2-4 while port 1 runs or is swept. No route R-S1-* is triggered.

**Decision.** Counts are sufficient (D-16): MEAS-07 ISR edge timestamps stay out of Phase 7. The cross-check keeps its stock channel on port 1 only (`xcheck:one-port1`); a run on ports 2..4 has no cross-check. The empty port 2 stands for the in-cable case only as far as plan assumption S1C-EMPTY-PORT says: the crosstalk with a fan plugged on the same port is covered by (d).

## S2: achievable sample and publish rate

**Question.** Which (sample period, batch) can the board and the Wi-Fi carry without holes, with a bounded arrival latency and a steady device sample clock (D-14)?

**Procedure.** `TestBenchSpikeS2` (72 min). For each of the seven pairs the core accepts (batch = publish / sample_ms an integer of at most 10): (50, 4), (50, 10), (100, 2), (100, 5), (100, 10), (200, 1), (200, 5): X, `C,<ms>,<batch>`, then port 1 at 1.0 held for 5 min idle (first second dropped, 299 s analysed), then the same 5 min under the S1 load (3 extra subscribed clients; ping not applied, see S1). Plan assumption S2-LENGTH: 5 + 5 min per pair instead of RESEARCH's 10 + 10. Metrics per phase: **holes** = seq gaps / expected records; **arrival latency** = (host arrival of the S line - device `t_us` of the record) minus the minimum of that difference over the pair's two phases (clock offset estimate), p99 **per record, so it includes the time a record waits for its batch to fill** (the first record of a batch waits (batch - 1) x sample_ms); **sample spacing** = |consecutive device `t_us` difference - period| p99 in ms. The sample-ring drop counter of the info text was read before and after each phase.

**Criteria (inclusive).** 0 missing records idle; <= 2 % missing under load; arrival p99 <= 500 ms (idle and load); spacing deviation p99 <= 1 ms (idle and load). Decision: the largest batch meeting all four, ties to the smaller sample period.

| Pair | Missing records idle / load | Records per phase | Arrival p99 ms idle / load (limit 500) | Spacing dev p99 ms idle / load (limit 1) | Ring drops idle / load | MinDwell bound | Meets all four |
|------|-----------------------------|-------------------|----------------------------------------|------------------------------------------|------------------------|----------------|----------------|
| 50 ms x 4 | 0 / 0 | 5980 | 167 / 166 | 0.022 / 0.023 | 0 / 0 | 1.2 s | pass |
| 50 ms x 10 | 0 / 0 | 5980 | 465 / 456 | 0.028 / 0.024 | 0 / 0 | 1.5 s | pass |
| 100 ms x 2 | 0 / 0 | 2990 | 117 / 116 | 0.012 / 0.012 | 0 / 0 | 1.2 s | pass |
| 100 ms x 5 | 0 / 0 | 2990 | 416 / 415 | 0.012 / 0.012 | 0 / 0 | 1.5 s | pass |
| 100 ms x 10 | 0 / 0 | 2990 | 915 / 914 | 0.010 / 0.014 | 0 / 0 | 2 s | fail |
| 200 ms x 1 | 0 / 0 | 1495 | 19 / 18 | 0.025 / 0.026 | 0 / 0 | 1.2 s | pass |
| 200 ms x 5 | 0 / 0 | 1495 | 815 / 816 | 0.027 / 0.027 | 0 / 0 | 2 s | fail |

Further numbers (S2.json): the arrival p50 is 101 / 73 ms for 50 x 4, 220 / 219 for 50 x 10, 33 / 31 for 100 x 2, 209 / 205 for 100 x 5, 418 / 436 for 100 x 10, 9 / 8 for 200 x 1 and 408 / 408 for 200 x 5 (idle / load); the p99 of the **last record of each batch** (pure transport and loop latency, no batching wait) is 14..20 ms in every pair and phase. The longest single arrival seen among the passing pairs was 486 ms (100 x 5 under load) and 470 ms for the chosen 50 x 10. The worst single sample-spacing deviation was 1.42 ms (50 x 4, under load): isolated, the p99 is 0.01..0.03 ms in all fourteen phases, so the device sample clock is steady. Pairs 100 x 10 and 200 x 5 fail only the arrival criterion, and only because of the batching wait ((batch - 1) x period = 900 ms and 800 ms); no pair lost a single record.

**Verdict: pass** (five of seven pairs meet all four criteria; no record was lost in any of the 14 phases of 1495..5980 records).

**Decision (D-14).** By the rule the chosen pair is **50 ms x 10** (largest batch meeting all four, ties to the smaller period): arrival p99 **465 / 456 ms** (margin 35 ms / 44 ms, all of it batching wait: 9 x 50 = 450 ms), 0 holes idle and under load, spacing p99 0.028 / 0.024 ms. `RunCmd` defaults become `--sample-ms 50 --batch 10` (applied at run time through the `C` command, no reflash; the firmware boots with 100 / 5). 100 ms x 5 (arrival p99 416 / 415 ms) is the fallback if the thin 35 ms margin on the 500 ms criterion ever matters: it has the same lookahead bound and half the sample rate.

**Lookahead bound and link allowance (07-05 `measure.MinDwell` = batch x sample_ms + 1 s).**

| Quantity | Value | Limit |
|----------|-------|-------|
| `MinDwell(50, 10)` | 10 x 50 ms + 1 s = **1.5 s** (same as the old default 100 ms x 5) | the built-in plans' shortest middle dwell is 6 s; the largest bound over the seven pairs is 2 s |
| S2 arrival p99 of the chosen pair (batching wait included) | 465 ms idle / 456 ms load | |
| S6 host-to-effect p99 | 18.5 ms | |
| sum, worse case | **483.5 ms** | <= 1 s link allowance of `MinDwell`: pass |

No route R-S2-RATE: a configuration meets all four criteria and the latency sum is inside the 1 s allowance.

**Inputs for the 07-09 gap-rule defaults.** Holes per 10 min: **0** in every pair, idle and under load (a total of 47,840 records in 14 phases of 5 min). Longest hole: **0 s**. Board ring drops: **0**. So the RESEARCH proposals (total > 2 %, single hole > 1 s) stay as the starting values; the measured link is far inside them, and the 2 % / 1 s limits are guard rails for a worse network, not tuned numbers. The load was three extra subscribed clients without the ping flood; a longer or harsher link than this bench network may differ.

## S3: cold-cache C6 build and offline rebuild (from the 07-04 SUMMARY)

**Question.** Does `make analyze-firmware` build the C6 firmware through the pinned image from an empty cache, and does a rebuild after a YAML change work with the network off?

**Procedure.** `ANALYZE_SECRETS=example make analyze-firmware` on an empty cache (`~/.cache/sil/analyze-firmware`), in the repo path; then a YAML change (`sample_ms` 100 to 110 plus a comment, restored afterwards) and a rebuild with `--network none`.

| Measured | Limit | Verdict |
|----------|-------|---------|
| cold build, network on: exit 0 in **365 s** (ESP-IDF 5.5.6, cmake 3.30.2, riscv32-esp-elf esp-14.2.0_20260121, esp-rom-elfs) | exit 0 | pass |
| cache afterwards: **3.2 GB** (`cache/` 2.9 GB, `build/` 338 MB) | recorded | |
| firmware (example secrets): `firmware.factory.bin` 950,928 B, `firmware.ota.bin` 885,392 B; flash 48.2 %, RAM 31.7 %, 52 % of the 0x1c0000 app partition free | recorded | |
| offline rebuild after a YAML change, `--network none`: exit 0 in **5 s** | exit 0 | pass |
| two simultaneous `build.sh --config` runs (flock) | both exit 0 | pass |

Rebuild with the real secrets on 2026-11-15 (offline, same cache): exit 0, `firmware.factory.bin` 951,024 B, `firmware.ota.bin` 885,488 B.
**Verdict: pass.** **Decision.** The one-time toolchain fetch is the documented locality exception; every later build is offline (MEAS-04).

## S4: fail-safe

**Question.** With no host attached, does the measuring firmware bring every fan to 100 % when its client goes away (killed, aborted, silently dead) and on boot, does it write no flash, and can a stray connection neither hold it nor trip it (MEAS-02, D-18, SC3)?

**Procedure.** `internal/analyze/measure/bench_failsafe_test.go`. The client that is killed or stopped is a child process (the test binary re-run as `TestBenchHelperClient`, env `SIL_BENCH_HELPER=hold:1:0.2:600000`): it aborts whatever ran, holds port 1 at 0.2 and prints the device time and port 1 count of every sample batch. The parent waits until the child's own trailing 2 s read below 50 % of the S0 reading (2018.3 rpm), then acts, and connects only after the child's connection is gone, so its own connection cannot keep the board "connected". It sends `I` after connecting, because the board republishes its info text only on boot, `I` and `C`, not on a fail-safe (the text read at connect time can be hours old). "Back at 100 %" is measured on device time: the first record at or after the fail-safe whose trailing 0.5 s of port 1 counts read at least 90 % of the S0 reading (a 1 s window is recorded as well). The applied level `k` the board reports in its records is recorded next to it: it shows what the firmware wrote to the ledc output, independent of what the fan does with it.

**Criteria (inclusive).** (a) boot: fs=boot, first full second of records at least 90 % of S0, count since boot consistent with full speed from 5 s on; (b) kill -9: fs=disconnect, at least 90 % within 3 s of device time after the fail-safe; (c) X: fs=abort, at least 90 % within 2 s; (d) silent link (SIGSTOP): fs=disconnect within 155 s of the child's last record; stray: no duty change, no fail-safe; audit: no `Writing N items ... W written` line with W above 0.

| Sub-row | Measured | Limit | Verdict |
|---------|----------|-------|---------|
| S4b fail-safe event | `fs=disconnect` at device time 87 ms after the child's last received record (three runs: 118, 60 and 87 ms) | fs=disconnect | pass |
| S4b applied level (firmware side) | records report `k` = 2047 = max from **13 ms** after the fail-safe (the last record before it: 409 = 0.2) | recorded | |
| S4b port 1 back at 90 % (fan side) | 1860 rpm (>= 1816) reached **10013 ms** after the fail-safe; 840-900 rpm at +1 s, 1140 at +4 s, 1440 at +6 s, 1680 at +8 s, 1920 at +12 s, 2040 at +16 s (500 ms windows); the same with a 1 s window | <= 3000 ms | **fail** (route R-S4-FAILSAFE) |
| S4c abort (X) | not run: the plan stopped at the S4b miss | fs=abort, <= 2000 ms | pending |
| S4d silent link (SIGSTOP) | not run | <= 155 s | pending |
| S4 stray connection | not run | no duty change, no fail-safe | pending |
| S4 flash audit | not run | written = 0 | pending |
| S4a boot | not run (needs the power cycle, Task 2) | see criteria | pending |

**Reading of the S4b miss.** The firmware did its part within milliseconds: the board noticed the killed client, wrote 100 % to all four ports (`k` = max in the very next record, 13 ms after the event) and reported `fs=disconnect`. What the 3 s limit cannot be met by is the fan: the P12 Pro PST accelerates by about 90..150 rpm per second from the 0.2 duty speed (~900 rpm), so 90 % of its 100 % speed (1816 rpm) is reached after about 10 s whatever the board does. The same acceleration shows in S1 and S0, which discard the first 10..15 s after a step to 100 %. The limit was written for a fan that spins up in a second or two. Nothing in the firmware, the limits or the tests was changed to make S4b pass.

**Route R-S4-FAILSAFE (07-07 planning notes): waiting for the maintainer.** The route's action (`/gsd-debug` on the fail-safe wiring, rebuild, OTA) does not fit the evidence: the wiring works. The decision is the maintainer's: (1) accept the fan's own spin-up and judge S4b/S4c on the board's applied level (`k` = max within 3 s / 2 s of the fail-safe) with the fan's 10 s to 90 % recorded as a property of ACFAN00350A, or (2) keep the fan-speed criterion and its limits as written (S4b and S4c then stay fail for this fan), or (3) another criterion. The tests judge the fan's speed as written; they are unchanged. D-18 context: the board cools nothing, and a fan that spins up in 10 s after a host loss is a property of the fan.

## S5: ledc depth, frequency, applied duty

**Question.** Is the stock `ledc` output at 25 kHz really 11 bits (RESEARCH A5), so the applied duty is `Quantise(d, 2047)` and the host's quantised view matches the board?

**Procedure.** `TestBenchSpikeS5`: for each d of {0, 0.01, 0.35, 0.5, 0.999, 1}: X, `Q,i,1,d,3000`, wait for its go event, `D,1`, read the ledc event; also the first sample record of the segment.

**Criteria (inclusive).** go `k` == `Quantise(d, 2047)`, go `max` == 2047, first record `k` equal; ledc frequency 24750..25250 Hz for d in 0.01..0.999 (at 0 and 1 the stock output stops the channel: recorded, not asserted).

| d | go k (want) | go max | first record k | ledc duty_reg (verbatim) | ledc freq_hz | Limit on freq | Verdict |
|---|-------------|--------|----------------|--------------------------|--------------|---------------|---------|
| 0 | 0 (0) | 2047 | 0 | 0 | 25000 | not asserted | pass |
| 0.01 | 20 (20) | 2047 | 20 | 20 | 25000 | 24750..25250 | pass |
| 0.35 | 716 (716) | 2047 | 716 | 716 | 25000 | 24750..25250 | pass |
| 0.5 | 1024 (1024) | 2047 | 1024 | 1024 | 25000 | 24750..25250 | pass |
| 0.999 | 2045 (2045) | 2047 | 2045 | 2045 | 25000 | 24750..25250 | pass |
| 1 | 2047 (2047) | 2047 | 2047 | **2045** | 25000 | not asserted | pass |

**Verdict: pass.** RESEARCH A5 holds: 11-bit depth, `max_duty` 2047, 25000 Hz exactly. At d = 1 the duty register reads 2045, not 2047
(the stock ledc output drives 100 % through its full-on path; the register read-back is not the applied level there). The firmware
reports its own applied level k = 2047 for d = 1 and the host follows it, so recordings are unaffected.

**Decision.** `max` = 2047 for 07-12's quantised recovery leg and `simulate --duty-bits 11`. No route R-S5-LEDC.

## S6: command latency and switch jitter

**Question.** Does the device own dwell timing (switch spacing equal to the dwell), and how long does a command take to take effect (sizes the lookahead and the stale timeout)?

**Procedure.** `TestBenchSpikeS6`: (a) 20 times X, then `Q,i,1,0.5,2000`, measuring host send time to the arrival of its go event, and the go `t_us` mapped to host time with the offset estimate (min over all lines of host arrival minus `t_us`, which contains the least device-to-host delay, so it
over-states the host-to-effect latency by that); (b) a chain of 100 segments of 1 s at alternating 0.4/0.6 driven through the Meter session, `Q(i+1)` sent when `go(i)` arrives, 99 spacings between consecutive go `t_us`.

**Criteria (inclusive).** every spacing 999000..1001000 us; host-to-effect latency p99 recorded.

| Measured | Limit | Verdict |
|----------|-------|---------|
| switch spacing over 99 segment pairs: min **999980** us, max **1000323** us, mean 1000003.2, sd 33.1 | 999000..1001000 | pass (0 out of band) |
| send to go-event arrival (20 commands): p50 **6.2** ms, p99 **19.8** ms (max 19.8) | recorded | |
| host to effect (offset-mapped, upper estimate): p50 **4.6** ms, p99 **18.5** ms | recorded | |
| `err` events | 0 | pass |

**Verdict: pass.** **Decision.** The device owns dwell timing to +0.32 ms / -0.02 ms. No route R-S6-TIMER. The host-to-effect p99 (18.5 ms) is far inside the 1 s link allowance of `measure.MinDwell`.

