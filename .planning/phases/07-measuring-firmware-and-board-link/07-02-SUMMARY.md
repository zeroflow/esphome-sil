---
phase: 07-measuring-firmware-and-board-link
plan: 02
subsystem: native-api-client
tags: [golang, esphome-native-api, noise, protobuf-wire, golden-bytes, keepalive, fake-server]
status: complete

requires:
  - phase: 01-sim-core
    provides: "internal/apiclient/probe.go: the Noise_NNpsk0 handshake, frame/readFrame, ProbeError kinds and the clock-injected deadline pattern that this plan splits into a shared transport"
provides:
  - "internal/apiclient/apiproto: stdlib-only hand-rolled codec of the ESPHome 2026.10.1 native API messages sil uses (hello, disconnect, ping ids, device info, six entity kinds, five state kinds, text/number/button/switch commands, logs), pinned by golden bytes generated in the pinned image"
  - "internal/apiclient.Dial / Conn: long-lived Noise-only client with one reader goroutine, one write mutex, ping and disconnect answers, entities by name (Entities, Need), SubscribeStates, SubscribeLogs, DeviceInfo, TextCommand, ButtonPress, NumberCommand, Done, Err, Close"
  - "internal/apiclient/transport.go: the single Noise handshake and frame implementation shared by Probe and Conn"
  - "internal/apiclient/apitest: in-process fake Noise native API server for 07-05 (meterfake), 07-06/07-07 and 07-10"
affects: [07-05, 07-06, 07-07, 07-10, 07-12]

actuals:
  tokens: 21895
  tasks: 3
  commits: 7

plan_head_before: 0f8f1a57ea75b074c2e6ca5d9f480f2db71bca83
plan_head_after: c001f10

tech-stack:
  added: []
  patterns:
    - "Codec in its own stdlib-only package so client and fake server share it without an import cycle; golden bytes from the real image keep the two from agreeing on a wrong field number"
    - "Entity list requested once and cached; a cancelled Entities call leaves the connection usable and a later call gets the late answer"
    - "A full state buffer ends the connection with a protocol error (no silent drop); logs are best effort with a counter"
    - "Test waits are bounded through clock.WithTimeout on the real clock, so the wall-clock lint covers the tests too"

key-files:
  created:
    - internal/apiclient/apiproto/apiproto.go
    - internal/apiclient/apiproto/apiproto_test.go
    - internal/apiclient/transport.go
    - internal/apiclient/conn.go
    - internal/apiclient/conn_test.go
    - internal/apiclient/apitest/server.go
  modified:
    - internal/apiclient/probe.go

key-decisions:
  - "Entities are requested once and cached on the Conn; Need and Entities share the list, so a ctx-cancelled call cannot corrupt a later one"
  - "Need keys its result by entity name, so wanted names must be unique (a duplicate is refused); kind and name must both match as exact UTF-8 bytes"
  - "Close sets a closing flag, sends DisconnectRequest, waits at most RequestTimeout for the DisconnectResponse and then closes; a second call waits for the first and returns nil"
  - "SubscribeLogs drops a line when its consumer is slow and counts it (DroppedLogs); only the states channel fails closed"
  - "apitest closes a connection after answering a DisconnectRequest, like the device, and gained two additive options (HoldEntities, NoDisconnectAnswer) so cancellation and silent-peer tests need no private hooks"

patterns-established:
  - "Message table kept in one place: entityKinds map plus IsListEntity/IsState so the client dispatch and the decoders cannot drift"
  - "RED for Go compile-bound tests: compile-only stubs ride with the failing-test commit so the targets fail on assertions, not on the build"

requirements-completed: []  # MEAS-05 is also declared by 07-01, 07-05, 07-10 and 07-12; the shared-ID gate (requirements.ready-ids) left it open

coverage:
  - id: D1
    description: "Noise-only client: a plaintext answer is refused as plaintext_api, a rejected, wrong-key or incomplete handshake as handshake_rejected, with no plaintext fallback, and the key never appears in an error"
    requirement: MEAS-05
    verification:
      - kind: unit
        ref: "internal/apiclient/conn_test.go#TestConnRefuses (plaintext API, rejected handshake, wrong key, short key, closed port, silent peer, cancelled context) with noKey scan of every error"
        status: pass
    human_judgment: false
  - id: D2
    description: "Message ids and field numbers equal the pinned ESPHome 2026.10.1 api.proto, pinned by golden bytes generated in the image (the six strings of the plan plus hello, six entity kinds, device info, switch command, logs, missing states)"
    requirement: MEAS-05
    verification:
      - kind: unit
        ref: "internal/apiclient/apiproto/apiproto_test.go#TestGolden,TestDecodeGolden,TestRoundTrip,TestDecodeIsStrict"
        status: pass
    human_judgment: false
  - id: D3
    description: "Keepalive: every PingRequest is answered from the reader goroutine within 1 s while three goroutines write commands (100 pings, -race -count=3); a DisconnectRequest is answered then closes the connection; Close sends DisconnectRequest and returns after the answer or RequestTimeout"
    requirement: MEAS-05
    verification:
      - kind: unit
        ref: "internal/apiclient/conn_test.go#TestConnPing,TestConnDisconnect,TestConnClose (go test -race -count=3)"
        status: pass
    human_judgment: false
  - id: D4
    description: "Entities by name: Need returns the entities or one missing_entity error naming every missing name with its kind and listing what the board offered; empty lists, case, trailing space, decomposed umlauts and wrong kind all count as missing"
    requirement: MEAS-05
    verification:
      - kind: unit
        ref: "internal/apiclient/conn_test.go#TestConnNeed"
        status: pass
    human_judgment: false
  - id: D5
    description: "Caps and edge cases: message over MaxMessage, length beyond the frame, 5000-byte name and a full states buffer are protocol errors; missing_state and empty text are delivered as such; a 256-byte text command is refused before sending; a cancelled ctx leaves the connection usable"
    requirement: MEAS-05
    verification:
      - kind: unit
        ref: "internal/apiclient/conn_test.go#TestConnRefuses,TestConnStates,TestConnCommands,TestConnCancel"
        status: pass
    human_judgment: false
  - id: D6
    description: "Probe keeps its exact surface, kinds and tests while running on the shared transport"
    requirement: MEAS-05
    verification:
      - kind: unit
        ref: "internal/apiclient/probe_test.go#TestProbe* (file has no diff); make test-pkg for apiclient, supervisor, cli, lint"
        status: pass
    human_judgment: false
  - id: D7
    description: "The client works against the real ESPHome host firmware, not only against the in-process fake"
    requirement: MEAS-05
    verification:
      - kind: other
        ref: "07-10 contract test (client half proven against apitest only)"
        status: unknown
    human_judgment: true
    rationale: "The plan's own success criteria assign the contract half against the host firmware to 07-10; this plan proves the client against a fake that shares its codec, with the codec pinned by image-generated golden bytes"
---

# Phase 7 Plan 2: Native API Client Summary

**Noise-only long-lived ESPHome native API client (`apiclient.Dial`) with a stdlib-only codec pinned by golden bytes from the pinned 2026.10.1 image, answering pings and disconnects from its reader goroutine, finding entities by name, and an in-process fake server for tests.**

## Performance

- **Duration:** about 14 min (21:51 to 22:05 UTC, 2026-11-14)
- **Tasks:** 3 (tracer, TDD auto, auto)
- **Commits:** 7 (5 code, 2 docs: summary, state)
- **Files:** 6 created, 1 modified

## Accomplishments

- `Dial` runs the Noise_NNpsk0 handshake with the board key and the Hello exchange under the injected clock, then hands the socket to one reader goroutine. Plaintext is refused (`plaintext_api`), a rejected, wrong-key or incomplete handshake is `handshake_rejected`, and no error carries the key (every refusal test scans for the key in raw, base64 and hex form).
- The codec (`apiproto`) covers the full message table of the plan. Its golden test pins the six byte strings of the plan plus hello, six entity kinds, device info, switch command, logs and missing states, all generated with `docker run --rm --pull=never --network none` and aioesphomeapi's protobuf code inside the pinned image. Decoders are strict: truncated fields, wrong wire types, groups, field number 0 and any length-delimited field over 4096 bytes are errors; unknown fields are skipped by wire type.
- Keepalive: the reader answers `PingRequest` at once under the write mutex, answers `DisconnectRequest` and closes, and `Close` sends `DisconnectRequest`, waits at most `RequestTimeout` and closes. 100 pings were answered within 1 s while three goroutines wrote commands, under `-race -count=3`.
- `Need` returns entities by kind and exact name, or one `missing_entity` error that lists every missing name with its kind and everything the board offered (or "no entity").
- States are never silently dropped: a full buffer closes the connection with a protocol error; `missing_state` and empty text arrive as sent. Text commands over 255 bytes (counted in bytes) are refused before anything is written.
- `Probe` is now a thin user of `transport.go`; `probe_test.go` has no diff and the package doc describes both users.

## Task Commits

1. **Task 1 (tracer): dial a fake Noise board, find entities by name, subscribe, command** - `43b5380` (feat)
2. **Task 2 RED: failing tests for golden bytes, keepalive, close, refusals, Need, states, commands** - `04f435b` (test)
3. **Task 2 GREEN: session kept alive and failing closed** - `cbc90a1` (feat)
4. **Task 3: readiness probe on the shared transport** - `5981679` (refactor)
5. **Post-hoc fix: fake server cleanup hang and ping load pacing** - `c001f10` (fix)

The tracer gate: the tracer `<verify>` is automated-only and `human_verify_mode` is `end-of-phase`, so it was re-run end to end (TestConnTracer under -race, count 5, and TestNoWallClock) before expanding; both passed.

## TDD evidence (Task 2)

RED was verified with `check tdd-red-evidence` (verdict `RED_EVIDENCE_OK`, target `TestGolden` failed, 12 of 24 top-level tests failing). The Go tool's output is not TAP, so a small converter in the scratchpad turned `go test -json` results into the TAP summary the checker parses. GREEN (`cbc90a1`) passes `make test-pkg PKG=./internal/apiclient/... RUN=.`, the `-race -count=3` run of TestConnPing and TestConnClose, and a `-count=15` soak with no flake after the test fix below.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] RED commit carries compile-only stubs**
- **Found during:** Task 2 (RED)
- **Issue:** Go test files that reference not-yet-existing functions fail the build, which is `INVALID_RED`, not an assertion failure.
- **Fix:** The RED commit adds signature-only stubs (apiproto encoders and decoders returning nil or an error, four Conn methods returning "not implemented") and two inert `ServerOptions` fields, so the target tests fail on assertions.
- **Files modified:** internal/apiclient/apiproto/apiproto.go, internal/apiclient/conn.go, internal/apiclient/apitest/server.go
- **Commit:** 04f435b

**2. [Rule 1 - Bug] Test flake: server Send after the client closed**
- **Found during:** Task 2 (GREEN soak)
- **Issue:** the "full states buffer" subtest used `t.Fatal` on a server write error, but the client intentionally closes at the third state, so later writes see a broken pipe.
- **Fix:** later sends ignore their error; a `-count=15` soak and the repeat runs passed afterwards.
- **Files modified:** internal/apiclient/conn_test.go
- **Commit:** cbc90a1

**3. [Rule 2 - Missing critical functionality] Duplicate wanted names refused in Need**
- **Found during:** Task 2
- **Issue:** the result map is keyed by name, so two wants with the same name and different kinds would silently overwrite each other.
- **Fix:** `Need` returns a protocol error naming the duplicate. Documented on `Need`.
- **Files modified:** internal/apiclient/conn.go
- **Commit:** cbc90a1

**4. [Rule 1 - Bug] Test hang at GOMAXPROCS=1**
- **Found during:** final soak (`-cpu 1,2 -count=5`, which timed out after 600 s) after the summary was first written
- **Issue:** TestConnPing's three spinning command writers could starve the scheduler on one CPU, so a ping missed its 1 s bound; the test then failed and `apitest.Server.close` hung, because a server loop blocked on a full `Received` buffer was never told to quit.
- **Fix:** `Server.close` now closes every ServerConn; the ping test writes a steady load (200 microsecond pause per command) instead of a spin. `-race -count=3 -cpu 1,2,4` of the ping and close tests and `-count=2 -cpu 1,2` of the whole package pass.
- **Files modified:** internal/apiclient/apitest/server.go, internal/apiclient/conn_test.go
- **Commit:** c001f10

### Other differences from the plan text (no behaviour risk)

- Task 1 said transport.go would hold its own copies of frame and readFrame under new names. It calls probe.go's `frame` and `readFrame` instead, and Task 3 moved them (and the Noise constants) into transport.go, so there was never a second copy. The handshake itself was duplicated between `exchange` and `handshake` for the length of Task 1, as planned.
- Four Task 2 tests passed already at RED (TestConnPing, TestConnDisconnect, the length-beyond-frame and 5000-byte-name refusals) because the plan itself puts ping and disconnect answering in Task 1's reader and the strict field cap in the decoder. They are characterization tests; the new behaviour (Close semantics, MaxMessage, full buffer, Need text, new state kinds, new commands, DeviceInfo, logs, text cap) failed as intended.
- The unreachable error text for a failed HelloRequest encryption changed from "cannot encrypt the hello request" to "cannot encrypt a message" now that Probe and Conn share one writer. Every reachable Probe error kind and message is unchanged and probe_test.go has no diff.
- `apitest.ServerOptions` gained two additive options, `HoldEntities` and `NoDisconnectAnswer`, and `Conn.DroppedLogs()` was added, none named in the interfaces block.

**Total deviations:** 4 auto-fixed (1 blocking, 2 bug, 1 missing functionality). **Impact:** none on the plan's contracts; all interface signatures of the plan are present.

## Known Stubs

None. No placeholder, TODO or empty-value wiring in the files of this plan.

## Issues Encountered

None open. The only executor-side note: `make test-pkg` for `./internal/cli/` takes about 137 s, so the Task 3 verification exceeds the default tool timeout and was run in the background.

## Verification

- `make test-pkg PKG='./internal/apiclient/...' RUN='.'` green under -race; `go test -race -count=3 -run 'TestConnPing|TestConnClose' ./internal/apiclient/` green; `-count=15` of the package green
- `make test-pkg PKG='./internal/apiclient/... ./internal/supervisor/ ./internal/cli/ ./internal/lint/' RUN='.'` green; `git diff --exit-code internal/apiclient/probe_test.go` clean
- `make test-pkg PKG=./internal/lint/ RUN=TestNoWallClock` green (tests included in the lint scan)
- `make vet && make fmt-check && git diff --exit-code go.mod go.sum` green (no new module)
- `go list -deps` of apiproto shows the standard library and apiproto only

## Next Phase Readiness

Ready for 07-05 (NativeBoard, meterfake on `apitest`) and the spikes: `apiclient.Dial`, `Need`, `SubscribeStates`, `TextCommand`, `ButtonPress`, `NumberCommand`, `Close` are in place. The client has only met the in-process fake; 07-10 proves it against the host firmware. Remember for 07-05: the device sends no pings of its own before 60 s of client silence, the client sends none, and a consumer that does not drain the states channel will lose the connection by design.

## Self-Check: PASSED

- Files: apiproto.go, apiproto_test.go, transport.go, conn.go, conn_test.go, apitest/server.go (created) and probe.go (modified) all exist
- Commits: 43b5380, 04f435b, cbc90a1, 5981679, c001f10 found in git log
- Acceptance criteria of all three tasks re-run and passing; `TextCommandRequest = 99` present in apiproto.go
