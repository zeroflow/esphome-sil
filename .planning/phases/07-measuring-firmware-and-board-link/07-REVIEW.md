---
phase: 07-measuring-firmware-and-board-link
reviewed: 2026-11-15T00:00:00Z
depth: standard
files_reviewed: 77
files_reviewed_list:
  - analyze/firmware/build.sh
  - analyze/firmware/components/fan_meter/backend_pcnt.cpp
  - analyze/firmware/components/fan_meter/backend_sim.cpp
  - analyze/firmware/components/fan_meter/fan_meter.cpp
  - analyze/firmware/components/fan_meter/fan_meter.h
  - analyze/firmware/components/fan_meter/__init__.py
  - analyze/firmware/components/fan_meter/meter_core.h
  - analyze/firmware/meter-c6.yaml
  - analyze/firmware/meter-common.yaml
  - analyze/firmware/meter-host.yaml
  - analyze/firmware/pins-rev4.0b.golden
  - analyze/firmware/secrets.example.yaml
  - analyze/firmware/vectors/meter_lines.tsv
  - analyze/README.md
  - components/sim_bus/__init__.py
  - components/sim_bus/sensor.py
  - components/sim_bus/sim_sensor.cpp
  - components/sim_bus/sim_sensor.h
  - e2e/meter_recovery_known_test.go
  - e2e/meter_recovery_test.go
  - e2e/meter_test.go
  - internal/analyze/compare/quantised_test.go
  - internal/analyze/compare/tolerance_test.go
  - internal/analyze/firmwarecfg/firmwarecfg_test.go
  - internal/analyze/fit/bands.go
  - internal/analyze/fit/curves.go
  - internal/analyze/fit/fit.go
  - internal/analyze/fit/identify.go
  - internal/analyze/fit/recovery_test.go
  - internal/analyze/fit/stopprofile_test.go
  - internal/analyze/measure/bench_failsafe_test.go
  - internal/analyze/measure/bench_spike_test.go
  - internal/analyze/measure/fakeboard.go
  - internal/analyze/measure/gaps.go
  - internal/analyze/measure/gaps_test.go
  - internal/analyze/measure/measure.go
  - internal/analyze/measure/measure_test.go
  - internal/analyze/measure/meter.go
  - internal/analyze/measure/meter_test.go
  - internal/analyze/measure/native.go
  - internal/analyze/measure/native_test.go
  - internal/analyze/measure/plan.go
  - internal/analyze/measure/plan_test.go
  - internal/analyze/measure/preflight.go
  - internal/analyze/measure/preflight_test.go
  - internal/analyze/meterfake/meterfake.go
  - internal/analyze/meterline/meterline.go
  - internal/analyze/meterline/meterline_test.go
  - internal/analyze/recording/recording.go
  - internal/analyze/recording/recording_test.go
  - internal/analyze/report/report.go
  - internal/apiclient/apiproto/apiproto.go
  - internal/apiclient/apiproto/apiproto_test.go
  - internal/apiclient/apitest/server.go
  - internal/apiclient/conn.go
  - internal/apiclient/conn_test.go
  - internal/apiclient/probe.go
  - internal/apiclient/transport.go
  - internal/apperr/codes.go
  - internal/cli/analyze_bench_test.go
  - internal/cli/analyze.go
  - internal/cli/analyze_outpath_test.go
  - internal/cli/analyze_real_test.go
  - internal/cli/analyze_report.go
  - internal/cli/analyze_report_test.go
  - internal/cli/analyze_run.go
  - internal/cli/analyze_run_test.go
  - internal/cli/analyze_test.go
  - Makefile
  - README.md
  - testdata/real/README.md
  - tests/cpp/stubs/esphome/components/sensor/sensor.h
  - tests/cpp/stubs/esphome/core/component.h
  - tests/cpp/stubs/esphome/core/defines.h
  - tests/cpp/stubs/esphome/core/log.h
  - tests/cpp/test_meter_core.cpp
  - tests/cpp/test_sim_count.cpp
findings:
  critical: 0
  warning: 5
  info: 5
  total: 10
status: issues_found
---

# Phase 7: Code Review Report

**Reviewed:** 2026-11-15
**Depth:** standard
**Files Reviewed:** 77 (the two `testdata/real/*.ndjson` fixtures excluded as instructed)
**Status:** issues_found

## Summary

I read in full the production code of the new surface: `internal/apiclient` (transport, conn, probe, apiproto),
`internal/analyze/measure` (meter, native, preflight, gaps, measure, plan), `internal/analyze/meterline`,
`internal/cli/analyze_run.go`, the firmware (`meter_core.h`, `backend_pcnt.cpp`, `backend_sim.cpp`, `fan_meter.*`,
`__init__.py`, the three YAML files, `build.sh`) and the sim_bus count sensor. The fit/report/recording files
and the test files were read selectively (the diff of `fit.go`, `bands.go`, `identify.go`, the `report.go`
render path, the recording reader limits, the e2e known-miss classifier). Test files were read only for
reliability problems.

No blocker was found. What I specifically checked and could not break:

- **Fail-safe on every exit of `run`.** The deferred `Abort` + `Close` (analyze_run.go:148) is registered
  immediately after `NewNativeBoard` and before `Preflight`, so every later return, panic and context
  cancellation goes through it. Before that point nothing has moved a fan (the only commands are `I` and `C`),
  and `meter.Close()` triggers the board's own disconnect fail-safe. `Abort` runs on its own context and
  budget, so a cancelled run context cannot starve it.
- **Noise transport.** The handshake never falls back to plaintext, the key length is checked before any
  network I/O, the key appears in no error string, frames are bounded (64 KiB read, `MaxMessage` after
  decrypt), writes are serialised so the nonce order is the wire order, and `Dial` closes the socket on every
  failure path (the `AfterFunc`/`stop()` handling is correct).
- **Goroutines.** `Conn` has one reader that is joined by `Close`; every `clock.WithTimeout` has its cancel
  deferred; `Meter`/`NativeBoard` start no goroutines of their own. The states channel is closed only by the
  reader goroutine that is its sole sender, so there is no send-on-closed.
- **C++ core.** `parse_uint`/`parse_decimal` are length-bounded, the command buffer is bounded, the event and
  sample queues drop (and count) instead of overflowing, `flush_batch` cannot overrun its line buffer, and the
  host `poll()` loop terminates (the early-fire re-arm in `switch_due` cannot trigger on the same monotonic
  clock).

The findings below are about secret/address hygiene at the edges, a validation gap that wastes a 20-minute run,
a firmware-build footgun, and counter width.

## Warnings

### WR-01: Redaction misses resolved, peer and local addresses; `scrub()` does not scrub

**File:** `internal/apiclient/probe.go:109`, `internal/apiclient/transport.go:234`, `internal/apiclient/conn.go:253`, `internal/analyze/measure/meter.go:122-129,414`
**Issue:** The requirement is that no board address ends up in output. The redactor only knows the literal
`--device` string, its host part, and (after the handshake) the MAC and names. The transport puts raw `net`
error text into `ProbeError.Msg` (`scrub` is only `strings.TrimSpace`, despite its name). Go's net errors carry
the resolved and the local endpoint:

- `dial tcp 192.168.4.50:6053: connect: connection refused` when `--device board.lan:6053` was given: the
  resolved IP is not in the redactor and goes to stderr/JSON.
- `read tcp 192.168.4.2:51234->192.168.4.50:6053: ...` (reset, timeout): the local source IP and port are never
  redacted, whatever `--device` looks like. This is a read/write failure on a live connection, the most likely
  failure on a bench network.

Pre-handshake, the redactor holds only `addr` (meter.go:122), so the MAC/name coverage added at line 129 does
not apply to dial errors at all.
**Fix:** Do not forward net error text. In `apiclient`, map `*net.OpError`/`*net.DNSError` to fixed strings
(`"cannot connect to the board"`, `"the board closed the connection"`) and keep the cause only as `Unwrap`
for tests. If the text is kept, add `nc.RemoteAddr()`/`nc.LocalAddr()` host parts to the redactor (resolve
once after `DialContext`), and make `scrub` do what its name says:

```go
func scrub(err error) string {
	var op *net.OpError
	if errors.As(err, &op) {
		return "network error (" + op.Op + ")"
	}
	return "connection failed"
}
```

Add a test that dials a hostname and asserts the resolved IP and `127.0.0.1:<ephemeral>` are absent from the
error.

### WR-02: Recording header limits are not checked before the run, so a bad `--board-id` or device version fails after 20 minutes

**File:** `internal/cli/analyze_run.go:54` and `:84`, `internal/analyze/measure/native.go:137-142`, `internal/analyze/recording/recording.go:133-143,373`
**Issue:** The reader rejects a header whose `board` or `esphome` is empty, longer than 64 bytes, or contains
a control character (recording.go:373, `checkText`). The writer (`NewWriter`) validates nothing, and the two
sources of those fields are only partly checked:

- `--board-id` is checked against `boardIDRE`, which has no length cap. A 70-character id passes.
- `esphome` is `DeviceInfo().ESPHomeVersion`, text from the board (up to `MaxString` 4096 bytes); `NewNativeBoard`
  only substitutes `"unknown"` for the empty case.

Either way `measure.Run` happily measures the whole plan, and the failure surfaces only at
`recording.Read(bytes.NewReader(buf.Bytes()))` (analyze_run.go:168) as "the run's own recording does not read
back", after about 20 minutes of fan time. The data is kept as `.invalid`, but the run is lost.
**Fix:** Validate the header with the reader's own rule before the first segment. Cheapest: have
`measure.Run` call a shared `recording.ValidateHeader(h)` (extract the `checkText` loop) before `NewWriter`
and return a `*PlanError`-like invalid-argument error; and cap the regexp in the CLI:

```go
if len(c.BoardID) > 64 || !boardIDRE.MatchString(c.BoardID) { ... }
```

and in `NewNativeBoard` sanitise or reject a device version that fails `checkText`.

### WR-03: Unbounded, unauthenticated device text flows into error messages; server-hello fields feed the redactor

**File:** `internal/apiclient/transport.go:96-100,110-111`, `internal/analyze/measure/meter.go:129,419-425`
**Issue:** (a) `perr(KindHandshakeRejected, "...: %s", strings.TrimSpace(string(hf[1:])))` copies the whole
rejection frame (up to 65 535 bytes, before any authentication) into the message. `Meter.connError` forwards
`pe.Msg` through `errf` without `clip`, so any peer that answers on the port can put 64 KiB of arbitrary text,
including control and ANSI escape characters, into stderr and the JSON error. Elsewhere in `meter.go` every
device-controlled string is passed through `clip` (160 bytes); this path was missed.
(b) The name and MAC in the server-hello frame are read before the Noise handshake and are not part of the
transcript (the prologue is constant), yet `DialMeter` adds `hello.MAC`, `hello.ServerName` and `hello.Name`
to the redactor. An on-path attacker who can rewrite that plaintext frame can make the redactor blank out
arbitrary 3-character-or-longer words of later messages. Low impact, but the redactor is a security control.
**Fix:** Bound and quote the text at the source:

```go
msg := string(hf[1:])
if len(msg) > 160 { msg = msg[:160] + "..." }
return sh, nil, perr(KindHandshakeRejected, "the firmware rejected the handshake: %q", msg)
```

For (b), take the MAC/name for the redactor from the authenticated `HelloResponse`/`DeviceInfo` only, or keep
the server-hello values but require `len >= 6` and no overlap with the fixed vocabulary of the messages.

### WR-04: `ANALYZE_SECRETS=example` writes a firmware with a public key and OTA password into the flashing output directory

**File:** `analyze/firmware/build.sh:56-60,150-163`, `Makefile` (`analyze-firmware` target)
**Issue:** With `ANALYZE_SECRETS=example` the build uses `secrets.example.yaml`: the API key is 32 bytes of
`0x01` (published in the repo) and the OTA password is `CHANGE-ME-ota`. The script then copies the result to
`analyze/firmware/build/firmware.factory.bin` and `firmware.ota.bin`, the same paths a real build and the
flashing instructions use, with nothing in the file name or the printed line marking it as a placeholder
build. A later `esptool`/OTA flash from that directory produces a board whose encrypted API and OTA are open
to anyone on the network. The `--offline-check` mode was careful not to touch `build/`; the example mode was
not.
**Fix:** Do not publish placeholder builds as flashable artifacts. Either skip the copy step when
`secrets_src` is the example file, or write to `$out/example/` with names such as
`firmware.example-secrets.factory.bin`, and print a line saying the image must not be flashed:

```bash
if [ "$secrets_src" = "$here/secrets.example.yaml" ]; then
  out="$here/build/example"
  echo "build.sh: built with PLACEHOLDER secrets; do not flash $out" >&2
fi
```

### WR-05: PCNT counts are read as `int` and widened; a 32-bit wrap makes the line unparseable

**File:** `analyze/firmware/components/fan_meter/backend_pcnt.cpp:44-50`, `analyze/firmware/components/fan_meter/meter_core.h:308`
**Issue:** `read_counts` takes `pcnt_unit_get_count` into an `int` and stores it into the `int64_t` that the
core calls "cumulative tach counts, int64". The core assumes a 64-bit monotone counter, the backend delivers a
signed 32-bit one. At 2 ppr and 2000 rpm (67 pulses/s, which is also what an idle board at its 100 % fail-safe
counts) the wrap is after about a year; a 4 ppr fan at 5000 rpm gets there in about 74 days. On wrap the value
becomes negative (and signed overflow is UB in the driver's accumulator). The Go parser rejects a `-` sign
(`parseUint`), so every later sample line is a `malformed sample line` and every `run` fails with
`measurement_invalid` until the board reboots, with a message that does not point at the counter.
**Fix:** Keep the 64-bit accumulation in the backend, from the unsigned 32-bit difference:

```cpp
int raw = 0;
pcnt_unit_get_count(this->units_[i], &raw);
this->total_[i] += static_cast<uint32_t>(raw) - this->last_raw_[i];  // modular delta
this->last_raw_[i] = static_cast<uint32_t>(raw);
out[i] = static_cast<int64_t>(this->total_[i]);
```

(`total_` as `uint64_t[4]`, updated only from `sample_tick`, which is already the single caller under the lock.)

## Info

### IN-01: `PreflightSeg` equals `MaxSeg`, so a legal 2000-segment plan collides with the preflight hold

**File:** `internal/analyze/meterline/meterline.go:33`
**Issue:** The comment says a plan of fewer than 2000 segments never uses segment 1999. `recording`
accepts exactly 2000 segments (`maxSegments = 2000`, indices 0..1999), so the last segment of such a plan has
index 1999 and shares its tag with the preflight hold. Today nothing breaks because the preflight consumes its
own events and ends with `Abort`, but the guarantee in the comment is false and the `meterfake` hold detection
(`Seg == PreflightSeg`, meterfake.go:535) would misclassify that segment.
**Fix:** Either cap run plans at 1999 segments in `CheckLookahead`, or raise `MaxSeg` to 2000 on both sides
(`meter_core.h` `MAX_SEG`) and make `PreflightSeg = MaxSeg`.

### IN-02: An explicit `--key` loses to a stale `SIL_BENCH_KEY`

**File:** `internal/cli/analyze_run.go:341-351`
**Issue:** Precedence is `--key-file`, then the environment, then `--key`. A command-line flag normally beats the
environment; here an inherited `SIL_BENCH_KEY` (for example from `bench.env` sourced earlier in the shell)
silently overrides a key the user typed, and the handshake then fails against the wrong board key with no hint
about which source was used. It is documented, but it is the inverse of the usual rule.
**Fix:** Order `--key-file`, `--key`, `SIL_BENCH_KEY`, or reject the combination of `--key` and the variable.

### IN-03: `windowRPM` is dead in production code and the test that covers it does not cover the real path

**File:** `internal/analyze/measure/preflight.go:77-80`, `internal/analyze/measure/preflight_test.go:61`
**Issue:** `windowRPM` is used only by `preflight_test.go`. The preflight computes rpm with `estimate.Rate`
(preflight.go:197-221). The band test therefore verifies a helper that the code under test never calls.
**Fix:** Delete `windowRPM` and drive the band test through `Preflight` with `meterfake`, or call
`estimate.Rate` in the test.

### IN-04: Handshake failure message prints `<nil>`

**File:** `internal/apiclient/transport.go:113-115`
**Issue:** `if err != nil || csW == nil || csR == nil { ... "the handshake did not complete: %v", err }` prints
`<nil>` when the library returns no error but no cipher states (a message that is not the last of the
pattern).
**Fix:** `if err == nil { err = errors.New("the answer was not the final handshake message") }` before
formatting.

### IN-05: The host-leg known-miss tolerance accepts a swing to the other side of the truth

**File:** `e2e/meter_recovery_test.go:192-196`
**Issue:** A known miss passes while `|fitted - truth| <= recorded error + band`. For `coast_tau_s`
(truth 6, recorded fit 2.53, error 3.47, band 0.9) a fit of 10.3 passes as "known", although it is the
opposite direction from what was recorded and the bug would then be a different one. `tach.noise_rpm`
(recorded fit 0, error 20, band 6) allows any fit up to 46. The test is a regression signal for the gap item,
so it should pin the direction.
**Fix:** Also require `sign(fitted - truth) == sign(recorded - truth)`, and optionally that the new error does
not exceed the recorded one by more than a small margin instead of a full band.

---

_Reviewed: 2026-11-15_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
