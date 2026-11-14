# Phase 7: Measuring Firmware and Board Link - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-11-14
**Phase:** 07-measuring-firmware-and-board-link
**Areas discussed:** Bench setup & flashing, Thinnest path to 1st recording, Who sequences / how samples flow, Fail-safe & abort semantics

---

## Bench setup & flashing

| Option | Description | Selected |
|--------|-------------|----------|
| Plain USB bench | Board on USB at the dev host, normal Wi-Fi | |
| Through hil-rig | Supervisor serial bridge, flasher, isolated HIL network | |
| USB now, hil-rig later | USB bench; hil-rig deferred | |

**User's choice:** Free text: "Rev 4.0 B-Sample Board + USB on my desk + network in IoT (<iot-subnet>, reachable by you)"

| Option | Description | Selected |
|--------|-------------|----------|
| Your Wi-Fi, gitignored secrets | secrets.yaml gitignored + example; Noise key per board | ✓ |
| HIL network values | Reuse published hil-network.yaml | |

| Option | Description | Selected |
|--------|-------------|----------|
| make target, USB first | build + analyze-flash target | |
| Build only, flash by hand | make builds; README documents flashing | ✓ |

Follow-up after the board change:

| Option | Description | Selected |
|--------|-------------|----------|
| Rev 4.0 (C6) only, amend reqs | Target Rev 4.0 B; amend MEAS-01..04 and roadmap | ✓ |
| Both, Rev 4.0 first | Shared core, per-board pin package, S2 must build | |
| Rev 3.3 stays the target | Use a Rev 3.3 board after all | |

| Option | Description | Selected |
|--------|-------------|----------|
| --device HOST:PORT, no IP in repo | flag/env var; bench tests skip without it | ✓ |
| gitignored bench.toml | local file with address/key/port | |

**Notes:** The board change was found during the discussion: Rev 4.0 B-Sample is an ESP32-C6 (N4, 4 MB), and its hardware package is on wifi-fancontroller branch `claude/feature-rev-4-0-network-modes`.

---

## Thinnest path to 1st recording

| Option | Description | Selected |
|--------|-------------|----------|
| Minimal NativeBoard + run | Smallest real NativeBoard + bare run, real rec_schema 1 | ✓ |
| Throwaway capture script | One-off tool + converter | |

| Option | Description | Selected |
|--------|-------------|----------|
| Built-in default + holdout as-is | Misfits are the finding | ✓ |
| Short exploratory plan first | Quick plan.toml first | |
| You decide | Planner picks | |

| Option | Description | Selected |
|--------|-------------|----------|
| 07-FINDINGS.md + recordings in testdata | Findings doc + committed real fixtures | ✓ |
| Findings doc only | Recordings stay local | |

| Option | Description | Selected |
|--------|-------------|----------|
| Agent runs, you on call | Agent drives over network; human checkpoints for physical steps | ✓ |
| You run everything | Maintainer runs commands and pastes output | |

---

## Who sequences, how samples flow

| Option | Description | Selected |
|--------|-------------|----------|
| Hybrid: device primitives | Host walks plan, device runs step/ramp/hold on device time | ✓ |
| Full plan on device | Upload whole plan; device runs end to end | |
| Host sequences everything | Dumb sampler (ARCHITECTURE §8); amend MEAS-03 | |

| Option | Description | Selected |
|--------|-------------|----------|
| Batched text_sensor lines | Several seq,t_us,count records per publish | ✓ |
| One text_sensor per sample | One publish per sample | |
| Spike decides | Lock only the principle | |

| Option | Description | Selected |
|--------|-------------|----------|
| Record gap, never fill | Seq hole kept; measurement_invalid above a limit | ✓ |
| Device ring buffer + resend | Lossless with resend protocol | |

| Option | Description | Selected |
|--------|-------------|----------|
| PCNT raw counts, spike-gated | Custom PCNT + esp_timer; stock pulse_counter cross-check | ✓ |
| Stock pulse_counter total only | No custom C++, no device stamp | |

| Option | Description | Selected |
|--------|-------------|----------|
| Float duty, report applied | ledc real bit depth, applied duty reported | ✓ |
| 0.1 % steps | number with step 0.1 | |

---

## Fail-safe & abort semantics

| Option | Description | Selected |
|--------|-------------|----------|
| Host heartbeat lease | Lease per command; 100 % if not renewed | |
| API disconnect only | MEAS-02 as written | |

**User's choice:** Free text: "Doesnt matter - it's for measurement only, no cooling". Recorded as: no extra watchdog, MEAS-02 as written.

| Option | Description | Selected |
|--------|-------------|----------|
| Base fan.toml bands | ±30 % of base max rpm, others 0 over 3 s | ✓ |
| Fixed generic bands | 300..5000 rpm, <30 others | |

| Option | Description | Selected |
|--------|-------------|----------|
| G-WR-03 before, rest after | G-WR-03 in thin path; others after first stop fit / hardening | ✓ |
| All in hardening | Fix everything after | |

---

## Claude's Discretion

- Spike list and pass criteria; firmware entity names and sample-line grammar; api.proto-based message set (Noise only); how the ANLZ-07 host-firmware leg is built; any rec_schema bump and plan timing changes (decided in 07-FINDINGS.md).

## Deferred Ideas

- Measuring firmware on hil-rig
- Rev 3.3 (ESP32-S2) pin package
- Heartbeat/lease watchdog (rejected for now)
- Device ring buffer + resend (rejected)
- Parallel multi-port measurement
