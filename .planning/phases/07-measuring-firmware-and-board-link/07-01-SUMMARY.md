---
phase: 07-measuring-firmware-and-board-link
plan: 01
subsystem: measuring-firmware
tags: [cpp, header-only, golang, wire-grammar, golden-vectors, fail-safe, sequencer]

requires:
  - phase: 06-fan-analysis-chain
    provides: "sim_protocol.h + frames.tsv precedent (header-only codec pinned by a shared TSV), Board seam that 07-03/07-05 extend"
provides:
  - "analyze/firmware/components/fan_meter/meter_core.h: portable header-only core (sequencer, batcher, line formatter, fail-safe) for the C6 backend (07-04) and the host backend (07-10)"
  - "analyze/firmware/vectors/meter_lines.tsv: 83 golden rows (sample, event, info, cmd_ok, cmd_bad, bad) read by C++ and Go"
  - "internal/analyze/meterline: leaf Go package parsing every device line and formatting every command, no clock, no analyze import"
  - "tests/cpp/test_meter_core.cpp wired into make test-cpp and make test-cpp-image (140 checks)"
affects: [07-02, 07-04, 07-05, 07-06, 07-10, 07-13]

actuals:
  tokens: 21535
  tasks: 3
  commits: 5

plan_head_before: c2a365c8f498cd745fda969693458e0cef53f10b
plan_head_after: a505c3737f2d57175ec6e9e72b21539113cdbd7b

tech-stack:
  added: []
  patterns:
    - "Portable header-only core with Backend/Sink hooks; thin per-platform backends bind it"
    - "One shared TSV pins a wire grammar for C++ and Go (the frames.tsv pattern); row kinds sample/event/info/cmd_ok/cmd_bad/bad"
    - "Refuse, never skip: every malformed command or device line maps to a named error code"

key-files:
  created:
    - analyze/firmware/components/fan_meter/meter_core.h
    - analyze/firmware/vectors/meter_lines.tsv
    - tests/cpp/test_meter_core.cpp
    - internal/analyze/meterline/meterline.go
    - internal/analyze/meterline/meterline_test.go
  modified:
    - Makefile

key-decisions:
  - "Sample seq starts at 1 and advances by exactly 1 per tick including dropped ticks; the ring (64) drops the newest record on overflow so a drop is a hole in seq"
  - "loop() merges the event queue and the sample ring by device-time stamp (events first on a tie) and flushes a partial batch before an event that falls inside it, so lines leave the core in stamp order without delaying events"
  - "An S line is split rather than exceeding 1024 bytes: with 19-digit counts ten records do not fit one line"
  - "switch_due fired early or stale re-arms the planned target instead of switching, so a coarse backend timer can neither skip a dwell nor lose the switch"
  - "Fail-safe writes all four ports unconditionally in order 1..4 and stamps fs after the last write; sequencer writes only ports whose level changes"
  - "Event queue holds 16 lines and drops the newest on overflow (never blocks); C applies only while idle and the backend follows sample_ms() to retime its sampler"
  - "Queue-full and busy refusals are state dependent: cmd_bad rows carry ';after=<cmd>|<cmd>' preludes and the Go side asserts the formatter does produce them"

requirements-completed: []  # MEAS-02 and MEAS-03 are also declared by sibling plans of phase 7 that have no SUMMARY yet; the shared-ID gate (requirements.ready-ids) left both open

coverage:
  - id: D1
    description: "Sequencer: a Q command starts at once on an idle core, a FIFO of four queues the rest, and each switch takes effect at effect_previous + dwell_previous on device time even when the callback is late"
    requirement: MEAS-03
    verification:
      - kind: unit
        ref: "tests/cpp/test_meter_core.cpp#queue_full,queue_runs_in_order,late_switch_no_drift,record_applied_k (make test-cpp)"
        status: pass
    human_judgment: false
  - id: D2
    description: "Fail-safe: boot, X, disconnect and an empty queue set all four ports to 100 percent, clear the FIFO, cancel the switch; abort wins over a due switch; fs is stamped after the last write"
    requirement: MEAS-02
    verification:
      - kind: unit
        ref: "tests/cpp/test_meter_core.cpp#abort_wins_over_due_switch,fs_stamped_after_last_write,disconnect,end_of_queue,boot_info,empty_core_holds_100"
        status: pass
    human_judgment: true
    rationale: "The logic is proven on a stub backend; whether a real board holds 100 percent on boot and on a dropped link is spikes S4/07-07 on hardware"
  - id: D3
    description: "Batched sample lines with device-time stamps, applied k and cumulative counts; ring overflow shows as a seq hole and is counted in drops"
    requirement: MEAS-03
    verification:
      - kind: unit
        ref: "tests/cpp/test_meter_core.cpp#path_line,vector_sample_line,ring_overflow_hole,sample_line_cap,device_time_order"
        status: pass
    human_judgment: false
  - id: D4
    description: "Strict command grammar (Q X C I D, 64-byte cap) with every refusal a named err event that changes no duty"
    requirement: MEAS-03
    verification:
      - kind: unit
        ref: "tests/cpp/test_meter_core.cpp#cmd_bad_* (22 vector rows), refusals, accepts_64_byte_command"
        status: pass
    human_judgment: false
  - id: D5
    description: "Go package internal/analyze/meterline parses every device line kind and formats every command, pinned by the same vectors; refuses over-cap, over-count, negative or non-integer, unknown-kind and non-proto-1 input"
    requirement: MEAS-03
    verification:
      - kind: unit
        ref: "internal/analyze/meterline/meterline_test.go#TestMeterLineVectors,TestFormatRefuses,TestQuantise,TestApplied (make test-pkg, -race)"
        status: pass
    human_judgment: false

duration: 45min
completed: 2026-11-14
status: complete
---

# Phase 07 Plan 01: Meter core and wire grammar Summary

**Portable header-only C++ measuring-firmware core (device-time segment sequencer, 4-deep FIFO, batched sample lines, 100 percent fail-safe) with its wire grammar pinned by 83 golden vectors that a new Go leaf package `meterline` parses and formats identically.**

## Performance

- **Duration:** about 45 min (start time not captured by timestamp; derived from the first task commit)
- **Started:** about 2026-11-14T21:00Z
- **Completed:** 2026-11-14T21:46Z
- **Tasks:** 3 (1 tracer, 2 TDD)
- **Files modified:** 6 (5 created, Makefile edited)

## Accomplishments

- `meter_core.h` implements D-13 hybrid sequencing, D-14 batching, D-15 seq holes, D-17 applied duty and the D-18 fail-safe with no ESPHome or ESP-IDF include, no heap, no wall clock; both the 07-04 C6 backend and the 07-10 host backend can bind it unchanged.
- The wire grammar is specified once in `meter_lines.tsv` (13 event rows, 3 info rows, 10 `cmd_ok`, 22 `cmd_bad`, 43 `bad` device-line refusals) and run by both `tests/cpp/test_meter_core.cpp` (140 checks, host g++ and the pinned image's gcc 14.2) and `TestMeterLineVectors`.
- `internal/analyze/meterline` has no clock and no `internal/analyze` import (`go list -deps` shows only itself), no new module dependency (`go.mod`/`go.sum` unchanged).
- Quantise is pinned on both sides to the same float32 rule: duty 0.5 at max 2047 gives k 1024.

## Task Commits

1. **Task 1 (tracer): one Q command through the core to a go event and a batched sample line, parsed by Go** - `fb472b7` (feat)
2. **Task 2: queue of segments on device time, fail-safe on every trigger, named refusals**
   - RED `d7988d7` (test): 35 failing checks, vectors for every event kind, info and command rows
   - GREEN `d7a408c` (feat)
3. **Task 3: parse every device line, format every command, refuse everything else**
   - RED `0b8c463` (test): 40 failing subtests, 43 `bad` rows, stubs for the missing signatures
   - GREEN `a505c37` (feat)

**Plan metadata:** the docs commit following this file.

## Files Created/Modified

- `analyze/firmware/components/fan_meter/meter_core.h` - namespace `esphome::fan_meter::core`: constants, `quantise`, `Backend`, `Sink`, `MeterCore`
- `analyze/firmware/vectors/meter_lines.tsv` - golden rows, kinds `sample event info cmd_ok cmd_bad bad`
- `tests/cpp/test_meter_core.cpp` - stub backend with lock-discipline checks, recording sink, vector reader, 140 checks
- `internal/analyze/meterline/meterline.go` - `ParseSamples/Event/Info`, `FormatSamples/Event/Info/Q/X/C/I/D`, `Quantise`, `Applied`, `LineError`, entity names
- `internal/analyze/meterline/meterline_test.go` - `TestMeterLineVectors`, `TestFormatRefuses`, `TestQuantise`, `TestApplied`
- `Makefile` - `test-cpp` and `test-cpp-image` run the meter core test against the vectors

## Decisions Made

See `key-decisions` above. Notes for the consumers of this contract:

- A backend must call `sample_tick()`/`switch_due()` from its timer task and everything else from the main loop, and must poll `sample_ms()` (it changes only through the idle-only `C` command) to retime its sampler.
- The Go side accepts `fs=none@0` in the info text (a core read before `boot()`); the three real fail-safe reasons are `boot`, `abort`, `disconnect`.
- `FormatQ` writes the duty as the shortest float64 text, so a legal 64-byte Q (long decimals) is accepted by the core but is never produced by Go.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Duty decimal capped at 24 characters**
- **Found during:** Task 2 (RED row `cmd_q_longest`)
- **Issue:** the Task 1 `parse_decimal` refused any duty text over 24 characters, although the grammar allows a decimal within the 64-byte command cap
- **Fix:** limit is now the command cap
- **Files modified:** `analyze/firmware/components/fan_meter/meter_core.h`
- **Verification:** `accepts_64_byte_command`, `cmd_ok_*`
- **Committed in:** `d7a408c`

**2. [Rule 1 - Bug] Vector row `bad_event_too_long` was 128 bytes**
- **Found during:** Task 3 (GREEN run)
- **Issue:** the row sat exactly on the 128-byte cap, so it was legal, not too long
- **Fix:** row lengthened to 129 bytes
- **Files modified:** `analyze/firmware/vectors/meter_lines.tsv`
- **Verification:** `TestMeterLineVectors/bad_event_too_long`
- **Committed in:** `a505c37`

**3. [Rule 3 - Blocking] The 64-byte Q row cannot live in the shared vectors**
- **Found during:** Task 3 (RED)
- **Issue:** `cmd_ok` rows must be reproduced byte for byte by the Go formatter, which writes the shortest float64 text and so never a 64-byte line
- **Fix:** row `cmd_q_longest` removed; `accepts_64_byte_command` builds the line in C++
- **Files modified:** `analyze/firmware/vectors/meter_lines.tsv`, `tests/cpp/test_meter_core.cpp`
- **Committed in:** `0b8c463`

**4. [Plan wording] Extra grammar conventions added to the vectors**
- `cmd_bad` expect may carry `;after=<cmd>|<cmd>` (queue_full and busy cannot occur on a fresh core), and `bad` rows pick their parser by name prefix (`bad_sample_`, `bad_event_`, `bad_info_`). Both documented in the TSV header.

---

**Total deviations:** 3 auto-fixed (2 Rule 1, 1 Rule 3) plus one documented convention extension.
**Impact on plan:** no scope change; all fixes are inside the plan's files.

## TDD Gate Compliance

Tasks 2 and 3 each have a `test(07-01)` RED commit followed by a `feat(07-01)` GREEN commit (`d7988d7`, `d7a408c`; `0b8c463`, `a505c37`). The RED runs failed on assertions for the planned behavior (35 and 40 failing checks, all tests discovered and compiling). No REFACTOR commit: nothing to clean up. Task 1 is a tracer and one `feat` commit.

## Issues Encountered

- Repo history is not green on the Go side between `d7988d7` and `a505c37`: the Task 2 vector rows (event kinds, info, commands) arrived before the Task 3 Go parsers, so `TestMeterLineVectors` was red at `d7988d7`, `d7a408c` and `0b8c463` (intended at the last). `make test-cpp` was green at every commit except the two RED commits that fail by design. The plan's task order and file lists force this; `a505c37` and everything after is green (`make check`: fmt-check, vet, race tests, test-cpp all pass).
- `0b8c463` carries stub signatures in `meterline.go` (`ParseInfo`, `FormatInfo`, `FormatX/I/C/D`) so the RED tests compile and fail on assertions rather than on a build error.

## User Setup Required

None - no external service configuration required.

## Known Stubs

None. The only stubs were the RED-commit signatures, replaced in `a505c37`.

## Threat Flags

None. All new surface (command parser on the board, device-line parser on the host) is the plan's T-07-01/T-07-02/T-07-03 and is mitigated: 64-byte cap before parsing, fixed buffers, strict grammar, length/record caps before decode, fail-safe takes the lock and clears the FIFO before writing 100 percent, a late switch on an idle core writes nothing.

## Next Phase Readiness

- 07-02 (native API client) and 07-03 (Board.Segment seam) are independent of this plan.
- 07-04 (C6 firmware build) can bind `Backend` to esp_timer/PCNT/ledc and `Sink` to the three text sensors; entity names are constants in `meterline`.
- 07-05 (NativeBoard) and its in-process fake device can use `meterline` for both directions.
- Open for later plans: whether a `fs=` info update on end-of-queue is wanted (currently only boot/abort/disconnect update it), and the event queue depth (16, drops newest) once spike S2 shows real publish rates.

## Self-Check: PASSED

- Created files exist: meter_core.h, meter_lines.tsv, test_meter_core.cpp, meterline.go, meterline_test.go (all FOUND).
- Commits `fb472b7`, `d7988d7`, `d7a408c`, `0b8c463`, `a505c37` exist; `git rev-list --count c2a365c..HEAD` = 5.
- Acceptance criteria re-run on the final tree: `make test-cpp` 140 meter checks pass (-Werror); `make test-cpp-image` passes with gcc 14.2.0; `make test-pkg PKG=./internal/analyze/meterline/ RUN=.` passes under -race; `go list -deps` lists no `internal/clock` and no `internal/analyze` package other than itself; `meter_core.h` has no `esphome/` or `esp_` include and no time call (grep hits are comments); Makefile has `test_meter_core` in both recipes; 43 `bad` rows; go.mod/go.sum unchanged.
- Plan verification: `make check` (fmt-check, vet, test, test-cpp) exit 0.

---
*Phase: 07-measuring-firmware-and-board-link*
*Completed: 2026-11-14*
