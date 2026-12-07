# Phase 8: execution aborted (2026-12-07)

The maintainer stopped the `/gsd-execute-phase 8` run during wave 2: "Stop the tasks. Abort." Then, asked what to keep: "Note what they have - e.g. measurements", and "Abort the whole phase run".

This file records what the run produced, so nothing has to be measured again. Nothing was reverted or deleted.

## Plans

| Plan | State | Commits |
|------|-------|---------|
| 08-01 | complete (SUMMARY) | 4668685, 55caaa3, ff0ceeb, a698385, 37a9214, c3581d1 |
| 08-02 | complete (SUMMARY) | 0b16af6, d9075d8, 4d1c38f, d896422 |
| 08-04 | complete (SUMMARY) | 2dc2938, e10170c, b1eb367, b66920e, f80f26a, 7c8053b, 106937a |
| 08-08 | complete (SUMMARY) | f373a18, 854c53f, b982cc4, 3cf9b5d |
| 08-05 | stopped at the Task 3 review checkpoint; no SUMMARY | b528e10 (tolerance), 3abb623 (hold-out + verdict) |
| 08-03 | stopped mid-plan by the orchestrator; no SUMMARY | be8bdcd, 1284e75; the rest is uncommitted, saved in `08-03-WIP.patch` |
| 08-06, 08-07 | not started | none |

**08-03 work in progress:**
- The executor's last words were "Both exit 0. Verify and commit Task 2."
- The uncommitted diff covers 9 files under `e2e/` and `internal/engine|supervisor/`. It is still in the working tree, and a copy is saved in `08-03-WIP.patch`.

## Measurements (committed, real bench)

The bench is the ARCTIC P12 Pro PST LN on port 1 of the Rev 4.0 B-sample. Every recording finished with exit 0 and no holes.

| Fixture (`testdata/real/`) | Plan | Segments | Samples | sha256 |
|---|---|---|---|---|
| `arctic-p12-pro-cal-default-r1.ndjson` | cal-default | 102 | 27,700 | `d6f5f50d7c7cee1dd6666a92cedad36638daeb00e9629fe8fac1a3bc29da44b4` |
| `arctic-p12-pro-cal-default-r2.ndjson` | cal-default | 102 | 27,700 | `f6a2b30d622f5725087c1bebdd5d665159e67a1cd19b4de134ecee9bf288e8f7` |
| `arctic-p12-pro-cal-default-r3.ndjson` | cal-default | 102 | 27,700 | `6036e8c0fa7c86b3066a32b92589c962f7e7d7b8fa4b11b4c9189faec574f23d` |
| `arctic-p12-pro-cal-holdout-r1.ndjson` | cal-holdout | 97 | 26,400 | `6eda0941095ee68dd042a915a3dbe60d01c64e8584f1eca786ff83fc7b2adce7` |

- **Gate 2 preflight:** port 1 at 1960 rpm, settled in [1400, 2600]; ports 2–4 counted 0.
- **Repeatability (r1 / r2 / r3):**
  - rms 10.12 / 9.61 / 9.66 rpm
  - steady 1.23 / 3.24 / 1.14 rpm
  - t90 0.23 / 0.37 / 0.18 s
- **Fit of r1** (`analyze/calibration/arctic-p12-pro-pst-ln/fit-r1.toml`):
  - Thresholds: `stop.duty` 0.08 (measured, from the PD-02 amendment); `start.duty` 0.085 (unobservable).
  - Lag: `tau_up` 4.892 s, `tau_down` 4.952 s.
  - Other values: `coast_tau` 0.259 s, `start.delay` 0.023 s, `noise_rpm` 4.9.
  - Up curve: `curve.up` is flat at 589 rpm from duty 0.09 to 0.2. The real low end reads 561, 522 and 582 rpm in r1.
- **Tolerance:** `tolerance.toml`, pre-registered from r1–r3, sha256 `403c2868ba3385a76ad737c72fc09d4577349ff7a8dacb0662bc0a18a488d8e9`.
  - The steady limit is 13.62 rpm.
  - In-sample, the fit already misses that limit on 16 of 21 steady points.
- **Hold-out verdict:** FAIL on 17 of 36 metrics.
  - `rms_windowed` 60.5 (limit 32), `start_duty_rms` 87.6 (limit 30), and 13 steady points between 15 and 42 rpm (limit 13.62).
  - The steady bias is 0.014 up and 0.010 down (limit 0.005).
  - Passing: every scored t90 step, `start_latency`, `start_duty`, `stop_duty` and `stop_duty_rms`.
  - The full record is in 08-FINDINGS.md `## Verdict (08-05)`.

## Open concern from the run (not verified)

The fitted lag is about 4.9 s, while the measured t90 in the repeat blocks is 0.18–0.37 s. 84 % of the hold-out squared error falls within 8 s after a command. Together with `coast_tau` 0.26 s against a prior of 5.0 s, this looks like a fit or identifiability problem rather than only the model form (F-04).

The steady limit, set from run-to-run noise, is also below what this model form reaches on its own recording. Both points need looking at before any re-plan or a new hold-out.

## 08-05 review answers (given, then superseded by the abort)

The maintainer answered "accept" (report and substitution) and "promote". The abort followed before the 08-05 continuation ran. Neither answer is recorded in 08-FINDINGS.md `## Review (08-05)`, and no promotion took place: `fans/` is unchanged.

## Bench outputs (gitignored, only in `reports/08/`)

- `report-holdout.html`, `report-r1.html`
- `fit-r1.json`, `repeat.json`, `attrib-*.json`
- `promoted-preview.toml` and `.diff`
- `gate2-*`, the raw `cal-*.ndjson` copies, and the run and holder logs

## Bench state at abort

The idle holder is left running at the maintainer's request (fan at 0 %, one API client):
- pid file: `reports/08/holder.pid`
- events: `reports/08/holder-events.txt`
- binary: `reports/08/sil-0805`

Stop it with the holder-off procedure in 08-01-PLAN.md before the next bench run.
