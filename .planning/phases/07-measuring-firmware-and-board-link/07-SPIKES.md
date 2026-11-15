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

_pending_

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

_pending_

## S6: command latency and switch jitter

_pending_
