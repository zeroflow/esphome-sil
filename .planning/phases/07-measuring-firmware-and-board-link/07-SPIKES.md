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

_pending_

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

07-07.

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

