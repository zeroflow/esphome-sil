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

## Files

Each line is `sha256  file`; the plan, segment count and size are in the second column.

```
09c57e3b785e20714472b48300fbe580ab53be75d9d06ed8598131c3a20d6528  arctic-p12-default-r1.ndjson
d6705e1a148d86945f6d1a29884a4a9bac9224aa7aa7064c374e3c6bc27e55b6  arctic-p12-holdout-r1.ndjson
```

| File | Plan | Segments | Samples | Holes | Duration | Size |
|------|------|----------|---------|-------|----------|------|
| `arctic-p12-default-r1.ndjson` | default | 102 | 24100 | 0 | 1205 s | 1,312,789 B |
| `arctic-p12-holdout-r1.ndjson` | holdout | 97 | 22700 | 0 | 1135 s | 1,236,679 B |

## Rules

- A fixture is never trimmed, smoothed, filled or re-written. If a fixture must change, record a new one
  (`-r2`) and keep or retire the old one with a reason here.
- A `rec_schema` bump keeps a reader for version 1, so these files stay valid (D-11).
- What the recordings show, and what is done about it, is in
  `.planning/phases/07-measuring-firmware-and-board-link/07-FINDINGS.md`.
- No address, key, SSID, PSK or MAC of the bench is in these files or in this README.
