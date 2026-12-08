# Real recordings (Phase 7, plan 07-08)

The first recordings of a real fan on a real board, taken with the bare `sil fan-analyze run` (07-05) and the
built-in Phase 6 plans, unchanged (D-10). They are regression inputs of `fit`, `verify` and `report`
(`TestRealRecordings`) and are never edited: each file is byte-identical to what `run` wrote, and
`TestRealFixturesScrubbed` checks its sha256 against the lines below and scans every byte for a device
address, API key, MAC, SSID and PSK. A recording that would need scrubbing is re-recorded instead.

## Provenance

| Item | Value |
|------|-------|
| Date | 2026-11-15 |
| Board | `wifi-fancontroller-rev4.0b` (Rev 4.0 B-sample, ESP32-C6-MINI-1-N4), fan on port 1, ports 2..4 empty |
| Measuring firmware | `analyze/firmware` (07-04/07-06), `fw=c6-2026.10.1`; `firmware.ota.bin` sha256 `c2b39c78618d99acb65940130841b05e0925482165f54bd5e51c6ca978c4fd3a`, `firmware.factory.bin` sha256 `da5a0651c3367f456715db797bbea35ec2e2b8d2b45c352d6a66bfe18c10cde5` |
| ESPHome | 2026.10.1 |
| Tool | `sil` built from the working tree on top of commit `2e0ebf4` (the header says `+dirty`: only planning files were modified) |
| Fan | ARCTIC P12 Pro PST LN, SKU ACFAN00350A (5-pack; datasheet page ACFAN00343A): 450-2000 rpm, 2 pulses per revolution, 0 dB mode (stops below 5 % duty), start voltage 3.3 V, 0.11 A at 12 V. It is NOT the plain P12 PWM PST that `fans/arctic-p12-pwm-pst.toml` describes |
| Sample period / batch | 50 ms x 10 (S2 decision), the `run` defaults; set through the `C` command at run time |
| Duty resolution | 11-bit ledc at 25 kHz: the `cmd` lines carry the applied duty `k / 2047`, not the plan duty |
| Counter | cumulative PCNT count of the board since its boot, so `n` and `seq` do not start at 0 |

### `arctic-p12-rest60-r1.ndjson` (Phase 07.1, plan 07.1-04)

Recorded on 2026-12-06 on the same board, firmware and fan as the two recordings above, with the plan
`default-rest60`: the default plan with its first rest lengthened from 20 s to 60 s (102 segments, 1245 s;
this later became the built-in default plan, a maintainer decision at the 07.1-03 checkpoint). It was taken
after a bench measurement the maintainer asked for, 24900 samples at 50 ms, 0 holes, 1,221,616 B. The header
says `+dirty`: the tool was the `sil` of the working tree at that time (commit `1dddb63`). The fan stops
inside the 60 s first rest, so the recording holds a start from rest: `start_duty` is scored and passes
(`TestRealRest60`). The ramp shows where the fan stops and starts: on the ramp down it still turns at the
applied 0.0801 (437 rpm) and is at 0 at 0.0699; on the ramp up it is at 0 at 0.0801 and turns at 0.0899
(671 rpm). The hysteresis is about 1 %, below the 0.03 probe step of `fit.Identify`, so both thresholds
stay unobservable in the fit (07.1-FINDINGS.md, F-02).

### `arctic-p12-pro-cal-default-r1.ndjson` (Phase 8, plan 08-01)

Recorded on 2026-12-07 on the same board, measuring firmware (`fw=c6-2026.10.1`, not reflashed) and fan as the recordings
above, with the campaign plan `cal-default` (`analyze/calibration/arctic-p12-pro-pst-ln/plan-default.toml`): the built-in
default plan with every `step` and `repeat` dwell at 25 s (PD-03, F-08), 102 segments, 1385 s. 27700 samples at 50 ms,
0 holes, 1,507,193 B; the preflight read port 1 settled at about 1970 rpm and ports 2-4 at 0. The header says `+dirty`:
the tool was the frozen `sil` built at commit `55caaa3` with unrelated planning files modified. It is the fit input of
the Phase 8 campaign (PD-06): `fit-r1.toml` is its fit with the campaign base. The fan is the ARCTIC P12 Pro PST LN
(PD-01). r2 and r3 (next paragraphs) are the repeatability pass.

### `arctic-p12-pro-cal-default-r2.ndjson` (Phase 8, plan 08-01)

Recorded on 2026-12-07 on the same board, firmware, fan and plan (`cal-default`) as r1, with the same frozen `sil` (built at
commit `55caaa3`; the header says `+dirty`) and a quiet bench before the run (no other API client). 27700 samples at 50 ms,
0 holes, 1,507,193 B, 1385 s; the preflight read port 1 settled at about 1962 rpm and ports 2-4 at 0. Repeatability pass
(PD-05): not a fit input (PD-06).

### `arctic-p12-pro-cal-default-r3.ndjson` (Phase 8, plan 08-01)

Recorded on 2026-12-07 on the same board, firmware, fan and plan (`cal-default`) as r1, with the same frozen `sil` (built at
commit `55caaa3`; the header says `+dirty`) and a quiet bench before the run (no other API client). 27700 samples at 50 ms,
0 holes, 1,507,193 B, 1385 s; the preflight read port 1 settled at about 2000 rpm and ports 2-4 at 0. Repeatability pass
(PD-05): not a fit input (PD-06).

### `arctic-p12-pro-cal-holdout-r1.ndjson` (Phase 8, plan 08-05)

Held-out recording, plan `cal-holdout` (`analyze/calibration/arctic-p12-pro-pst-ln/plan-holdout.toml`: the built-in
holdout plan with every `step` and `repeat` dwell at 25 s, PD-03), recorded on 2026-12-07 after the pre-registration commit
`b528e10` (the tolerance file exists in git before this recording does, F-09); never fitted. Same board, measuring firmware
(`fw=c6-2026.10.1`, not reflashed) and fan as r1..r3, taken with the frozen `sil` built at commit `3cf9b5d` (the header says
`+dirty`: unrelated planning files were modified) and a quiet bench before the run (holder off, no other API client).
97 segments, 1320 s, 26400 samples at 50 ms, 0 holes, 1,436,485 B; the preflight read port 1 settled at about 1985 rpm and
ports 2-4 at 0. It is judged once, against `fit-r1.toml` and `tolerance.toml` (verdict in 08-FINDINGS.md `## Verdict (08-05)`).

### `arctic-p12-pro-cal-rich-c1.ndjson.gz` (OpenSpec change `p12-pro-model`, task 6.1)

The fit input of the refinement rounds (`analyze/calibration/arctic-p12-pro-pst-ln/ROUNDS.md`). Plan `cal-rich`
(`plan-rich-c1.toml`, seed 1, generated by `gen-plan-rich.go`): rest, the threshold ramp of `cal-default`, the 1 %/2 %
staircase up and down at 20 s, the jump set, 30 min of seeded random steps and the repeat block. Recorded on 2026-12-08
(the header date is the board's, 2026-12-07) after `meter-idle-zero`, same board, measuring firmware (`fw=c6-2026.10.1`)
and fan as r1..r3, with the campaign `sil` built at commit `4a4efb7` (the header says `+dirty`: the uncommitted 08-03
test work). 383 segments, 6005.4 s, 120108 samples at 50 ms, 0 holes; the preflight read port 1 inside [1400, 2600] and
ports 2-4 at 0. It is the `gzip -n -9` of the 6,158,997 bytes `run` wrote (their sha256
`ca46fcf970abda7fa5cebd1eff56bb0f0e1bfd9d1e5c38d67cb8c73b8cd9969c`); the sha256 line below is of the `.gz` file.
Committed before any fit of it.

### `arctic-p12-pro-cal-rich-c2.ndjson.gz` (OpenSpec change `p12-pro-model`, task 6.2)

The scoring partner of c1: the same plan structure with seed 2 (`plan-rich-c2.toml`), so the fixed parts match c1 and
the 30 min random part differs. Recorded on 2026-12-08 right after c1, same board, measuring firmware, fan and campaign
`sil` (commit `4a4efb7`, `+dirty` as for c1). 414 segments, 6006.2 s, 120124 samples at 50 ms, 0 holes; the preflight
read port 1 inside [1400, 2600] and ports 2-4 at 0. It is the `gzip -n -9` of the 6,372,580 bytes `run` wrote (their
sha256 `fc468c3aef5b05ec3daa4ac2bdfa1e88ff9d74fd9b9ebb1c0d62528848d1fbfa`); the sha256 line below is of the `.gz` file.
Committed before any fit of it.

## Files

Each line is `sha256  file`; the plan, segment count and size are in the second column.

```
09c57e3b785e20714472b48300fbe580ab53be75d9d06ed8598131c3a20d6528  arctic-p12-default-r1.ndjson
d6705e1a148d86945f6d1a29884a4a9bac9224aa7aa7064c374e3c6bc27e55b6  arctic-p12-holdout-r1.ndjson
59711a45424e46dcb8de774a8b63092c13092d80b47c0fb4b68a7bf7863c9796  arctic-p12-rest60-r1.ndjson
d6f5f50d7c7cee1dd6666a92cedad36638daeb00e9629fe8fac1a3bc29da44b4  arctic-p12-pro-cal-default-r1.ndjson
f6a2b30d622f5725087c1bebdd5d665159e67a1cd19b4de134ecee9bf288e8f7  arctic-p12-pro-cal-default-r2.ndjson
6036e8c0fa7c86b3066a32b92589c962f7e7d7b8fa4b11b4c9189faec574f23d  arctic-p12-pro-cal-default-r3.ndjson
6eda0941095ee68dd042a915a3dbe60d01c64e8584f1eca786ff83fc7b2adce7  arctic-p12-pro-cal-holdout-r1.ndjson
49c9d0584af14f3786a59b5c25de1d6a8642b8e4f75c52de907578908a565c49  arctic-p12-pro-cal-rich-c1.ndjson.gz
eee852604ced0580bf0f6fcc338ad68b20145b38238402455192fe01bf3386a4  arctic-p12-pro-cal-rich-c2.ndjson.gz
```

| File | Plan | Segments | Samples | Holes | Duration | Size |
|------|------|----------|---------|-------|----------|------|
| `arctic-p12-default-r1.ndjson` | default | 102 | 24100 | 0 | 1205 s | 1,312,789 B |
| `arctic-p12-holdout-r1.ndjson` | holdout | 97 | 22700 | 0 | 1135 s | 1,236,679 B |
| `arctic-p12-rest60-r1.ndjson` | default-rest60 | 102 | 24900 | 0 | 1245 s | 1,221,616 B |
| `arctic-p12-pro-cal-default-r1.ndjson` | cal-default | 102 | 27700 | 0 | 1385 s | 1,507,193 B |
| `arctic-p12-pro-cal-default-r2.ndjson` | cal-default | 102 | 27700 | 0 | 1385 s | 1,507,193 B |
| `arctic-p12-pro-cal-default-r3.ndjson` | cal-default | 102 | 27700 | 0 | 1385 s | 1,507,193 B |
| `arctic-p12-pro-cal-holdout-r1.ndjson` | cal-holdout | 97 | 26400 | 0 | 1320 s | 1,436,485 B |
| `arctic-p12-pro-cal-rich-c1.ndjson.gz` | cal-rich | 383 | 120108 | 0 | 6005.4 s | 924,091 B (6,158,997 B raw) |
| `arctic-p12-pro-cal-rich-c2.ndjson.gz` | cal-rich | 414 | 120124 | 0 | 6006.2 s | 934,098 B (6,372,580 B raw) |

## Rules

- A fixture is never trimmed, smoothed, filled or re-written. If a fixture must change, record a new one
  (`-r2`) and keep or retire the old one with a reason here.
- A `rec_schema` bump keeps a reader for version 1, so these files stay valid (D-11).
- What the recordings show, and what is done about it, is in
  `.planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md`.
- No address, key, SSID, PSK or MAC of the bench is in these files or in this README.
