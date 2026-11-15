---
phase: 07-measuring-firmware-and-board-link
plan: 06
subsystem: bench-spikes
tags: [bench, spikes, esp32-c6, pcnt, ledc, wifi-latency, native-api, meas-01]
status: complete

requires:
  - phase: 07-04
    provides: "the measuring firmware, build.sh, analyze/README.md, the S3 numbers"
  - phase: 07-05
    provides: "measure.DialMeter / Meter, NativeBoard, MinDwell, sil fan-analyze run"
provides:
  - "internal/analyze/measure/bench_spike_test.go: benchMeter (skips without SIL_BENCH_DEVICE) and TestBenchSpikeS0, S1, S2, S5, S6 against the real board, JSON results to SIL_BENCH_OUT"
  - "07-SPIKES.md: S0, S1, S2, S3, S5, S6 measured, with inclusive limits, verdicts and decisions (S4 is 07-07)"
  - "run defaults --sample-ms 50 --batch 10 (S2 decision, D-14)"
affects: [07-07, 07-08, 07-09, 07-10, 07-11, 07-12]

actuals:
  tokens: 14000
  tasks: 3
  commits: 3
plan_head_before: 8c856c938971fec964b09dbcdc73d3eee248dbff
plan_head_after: 20ff39f336e242924059ea24493d72f84c3bff6d

tech-stack:
  added: []
  patterns:
    - "Bench tests dial through the product's own Meter session, record host arrival time per line on the injected clock, and write raw numbers as JSON to a scratch dir outside the repo"
    - "A spike that misses a criterion fails its test after the JSON is written and names its route id in the failure message"

key-files:
  created:
    - internal/analyze/measure/bench_spike_test.go
    - .planning/phases/07-measuring-firmware-and-board-link/07-SPIKES.md
  modified:
    - internal/cli/analyze_run.go
    - internal/cli/analyze_run_test.go
    - .planning/phases/07-measuring-firmware-and-board-link/deferred-items.md

key-decisions:
  - "Run defaults are 50 ms x 10 (S2 decision rule: largest batch meeting all four criteria); lookahead bound MinDwell 1.5 s, unchanged from 100 ms x 5"
  - "Arrival latency in S2 is per record and includes the batching wait, exactly as the planning notes define it; the 35 ms margin of 50 x 10 on the 500 ms criterion is all batching wait"
  - "SE of one 10 s window in S1(b) is taken as the SD of the twelve idle windows (the stricter reading)"
  - "The plain-P12 S0 band 1530..2070 rpm was judged as written for the P12 Pro; not widened"

requirements-completed: [MEAS-03]  # MEAS-01 is also declared by sibling plans (07-07, 07-08) without a SUMMARY yet; the shared-ID gate left it open

coverage:
  - id: D1
    description: "The measuring firmware runs on the real Rev 4.0 board; the pin table and the tach convention are proven by a 100 % reading on port 1 (S0)"
    requirement: MEAS-01
    verification:
      - kind: other
        ref: "TestBenchSpikeS0 against the board: port 1 2018.3 rpm, ports 2-4 count 0, stock 2018.0 rpm"
        status: pass
    human_judgment: true
    rationale: "The S0 band is the plain P12's 1800 rpm +/- 15 %; the fan is a P12 Pro (ACFAN00350A). 2018 rpm is inside the band as written, but ppr 2 as the fan's true value needs its rated speed confirmed from the label or datasheet"
  - id: D2
    description: "ledc depth, frequency and applied duty (S5), command latency and switch jitter (S6)"
    requirement: MEAS-01
    verification:
      - kind: other
        ref: "TestBenchSpikeS5 and TestBenchSpikeS6 against the board"
        status: pass
    human_judgment: false
  - id: D3
    description: "PCNT vs stock ISR fidelity idle and under load, no crosstalk (S1)"
    requirement: MEAS-01
    verification:
      - kind: other
        ref: "TestBenchSpikeS1 against the board (10.4 min)"
        status: pass
    human_judgment: false
  - id: D4
    description: "Achievable sample and publish rate for the seven pairs, run defaults set from it (S2)"
    requirement: MEAS-03
    verification:
      - kind: other
        ref: "TestBenchSpikeS2 against the board (72 min); make test-pkg PKG=./internal/cli/ RUN=TestFanAnalyzeRun"
        status: pass
    human_judgment: false
  - id: D5
    description: "Bench tests skip cleanly without SIL_BENCH_DEVICE; no address, key, SSID or MAC in the repo files"
    requirement: MEAS-01
    verification:
      - kind: unit
        ref: "make test-pkg PKG=./internal/analyze/measure/ RUN=TestBenchSpike (env unset); grep scan against bench.env values before each commit"
        status: pass
    human_judgment: false
---

# Phase 7 Plan 6: Bench spikes S0, S5, S6, S1, S2 Summary

**The measuring firmware runs on the real board and every spike passed: 2018 rpm on port 1 with nothing on ports 2-4, an 11-bit 25 kHz ledc, switch spacing within +0.32 ms of the dwell, PCNT and the stock ISR agreeing to 0.012 %, and no record lost in 72 minutes of S2; the run defaults are now 50 ms x 10.**

## Performance

- **Duration:** about 1 h 50 min of this continuation (07:10 to 09:00 local), of which S2 took 72 min of bench time and S1 10 min
- **Tasks:** 3 (task 1 a human-action carried out by the agent on the maintainer's authorisation, task 2 a tracer, task 3 auto)
- **Commits:** 3 measured in `plan_head_before..HEAD` (task 1 has none: its outputs are gitignored or outside the repo)
- **Files:** 2 created, 3 modified

## Task 1 (human-action, done by the agent: "OTA-by-agent")

- `analyze/firmware/secrets.yaml` (gitignored, never staged) holds the SSID and password copied from the sibling product repo's secrets, a fresh `openssl rand -base64 32` api_key and a fresh `openssl rand -hex 16` OTA password. `${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env` (mode 0600, directory 0700) holds the board address and the same key. No value was printed.
- `make analyze-firmware` with the real secrets: `firmware.factory.bin` sha256 `da5a0651c3367f456715db797bbea35ec2e2b8d2b45c352d6a66bfe18c10cde5`, `firmware.ota.bin` sha256 `c2b39c78618d99acb65940130841b05e0925482165f54bd5e51c6ca978c4fd3a`. They differ from the example-secrets build of the offline check (`a3c16c47...` / `3d82b25b...`), so the output was rebuilt.
- **One OTA flash**, pinned image 2026.10.1 with `--network host`, to the authorised address only: handshake retried once in plaintext (the old firmware had no OTA encryption), then upload 4.6 s, "OTA successful". The board came up on the same address with the Noise API on 6053; the Meter session dialled it and read `proto=1;fw=c6-2026.10.1` with the ESPHome compile time of the real-secrets build. No second flash was needed. The board address did not change (no DHCP surprise).
- Fan: the maintainer named it after the plan was written: **ACFAN00350A, ARCTIC P12 Pro PST**. The plan expected ACFAN00120A or ACFAN00170A. See Deviations.

## Accomplishments

- `bench_spike_test.go`: `benchMeter` dials the board from the environment (skip without `SIL_BENCH_DEVICE`, fail when the key is missing or not 32 base64 bytes), runs a pump goroutine that stamps every sample line, event and stock reading with host arrival time on the injected `clock.Real`, and shuts down load clients first, then `X`, then disconnect. The wall-clock lint holds (only clock methods).
- S0, S5, S6, S1, S2 each wrote a JSON result and recorded a row in `07-SPIKES.md`. A criterion miss fails the test with its route id after the JSON is on disk.
- S2 decided 50 ms x 10; `RunCmd` defaults follow.

## Spike results (07-SPIKES.md has the tables)

| Spike | Result |
|-------|--------|
| S0 | port 1 at 100 %: **2018.3 rpm** from PCNT counts at ppr 2 (limit 1530..2070), stock channel 2018.0 rpm, ports 2-4: 0 counts |
| S5 | `max_duty` 2047, 25000 Hz, go k equals `Quantise(d, 2047)` for all six duties; ledc register reads 2045 at d = 1 (recorded) |
| S6 | 99 switch spacings 999980..1000323 us (limit 999000..1001000); send to go arrival p99 19.8 ms; host to effect p99 18.5 ms |
| S1 | PCNT vs stock 0.012 % idle, 0.006 % under load, 0.054 / 0.080 % at 0.5 / 0.2 duty; load windows within 1.17 pulses of the idle mean (tolerance 2); empty port and ports 2-4 count 0 at every duty; 0 backward steps in 6250 records |
| S2 | 0 missing records in all 14 phases (47,840 records); 5 of 7 pairs meet all four criteria (100 x 10 and 200 x 5 fail only the arrival p99 through batching wait); chosen 50 x 10 |

No spike missed a criterion, so no route (R-S0-PINS, R-S0-PPR, R-S5-LEDC, R-S6-TIMER, R-S1-*, R-S2-RATE) was taken. RESEARCH A5 (11-bit ledc), A8 (ISR and PCNT sharing a pad at runtime) and A7 (Wi-Fi loss and latency) are settled by S5, S1 and S2.

## Task Commits

1. **Task 1** (human-action): no commit.
2. **Task 2** (tracer): `5520c6b` test(07-06): bench-gated spike S0 proves the pin table and tach on the real board
3. **Task 3** (auto): `c088b5b` docs(07-06): record spikes S5, S6 and S1 measured on the real board; `20ff39f` feat(07-06): record spike S2 and set the run defaults to 50 ms x 10

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Run tests assumed the old defaults although the plan said they pass flags explicitly**
- **Found during:** Task 3 step 5
- **Issue:** `TestFanAnalyzeRunTracer` asserted `sample_ms 100 / batch 5 / 11350 samples`, and two subtests of `TestFanAnalyzeRunRefusesShortDwell` ("1.45 s in the middle", "the bound follows the batch") relied on the default 100 / 5.
- **Fix:** the tracer test now expects the new defaults (50, 10, 22700 samples); the two short-dwell subtests pass `--sample-ms 100 --batch ...` explicitly, so they no longer depend on defaults. No production code besides the two default tags changed.
- **Files modified:** `internal/cli/analyze_run_test.go`
- **Commit:** `20ff39f`

### Environment deviations

**2. [Rule 3 - Environment] The S1/S2 ping flood could not run.** This user has no raw-socket capability and `ping_group_range` excludes it, so `ping` fails. The load is the plan's three extra subscribed clients only; the result files and 07-SPIKES.md say so ("ping not applied"). The extra subscribers are what multiplies the board's encode and send work, but the flood's extra Wi-Fi traffic is missing, so the 0-hole result holds for this load.

**3. [Fan SKU] The fan is ACFAN00350A (P12 Pro PST), not a plain P12.** The S0 band (1800 rpm +/- 15 %) and RESEARCH A1 come from the plain P12 datasheet. The band was **not** widened; S0 is judged as written (2018.3 rpm is inside 1530..2070) and 07-SPIKES.md says what that does and does not prove: pins and the counting chain are proven, but ppr 2 as the fan's own value rests on a band built for a different fan. **Open item for the maintainer:** read the rated maximum speed of ACFAN00350A (label or Arctic datasheet) and confirm it equals about 2018 rpm at 2 pulses per revolution before 07-08 reads the number as the fan's true speed. If the rating were about twice or half, ppr would be 1 or 4 and route R-S0-PPR applies. 07-08 should not reuse plain-P12 constants (the fan profile `fans/arctic-p12-pwm-pst.toml` is for the plain P12).

### Decisions on the plan's definitions

**4.** "SE" in the S1(b) window rule is not defined in the plan; it is read as the SD of the twelve idle window counts (0.51 pulses), which makes the tolerance `max(2, 1.53)` = 2 pulses. A standard error of the mean would be smaller and the rule stricter than any real fan could meet.

**5.** S2 arrival latency is per record, so it includes the batching wait, as the planning notes define it. This is what makes 50 x 10 land at 465 ms, 35 ms under the 500 ms criterion. If that margin is judged too thin, 100 x 5 (416 ms) has the same `MinDwell` bound.

## Auth gates

None. The board needed no authentication step beyond the Noise key the agent generated.

## Known Stubs

None.

## Threat Flags

None. The only new surface is test code that dials the board from the environment; T-07-18 (leak into the public repo) was gated by a grep of both committed files against the address, host, key, SSID and any MAC/IPv4 pattern before every commit; T-07-19 (extra subscribers) by closing them in the cleanup before the test returns.

## Issues Encountered

- `make check` failed once on `internal/engine` `TestReplayMatchesEngine/ideal_tach` (frame-count timing under parallel load, the family already in `deferred-items.md`). It passes alone with `-count=3`; `fmt-check`, `vet` and `test-cpp` pass. Logged as the fourth flake; not touched.

## Leftover state

Board left with the measuring firmware at its boot configuration (100 ms x 5, restored at the end of S2), all four ports at 100 % (every test ends with `X` and a disconnect), only the measuring firmware's own connection model, no extra native API client. `bench.env` and `secrets.yaml` stay in place for the next bench plans (07-07 onward). No containers or processes of this plan remain.

## Self-Check

## Self-Check: PASSED

Found: `internal/analyze/measure/bench_spike_test.go`, `07-SPIKES.md`, `internal/cli/analyze_run.go`; commits `5520c6b`, `c088b5b`, `20ff39f`; `analyze/firmware/secrets.yaml` is ignored and untracked.
