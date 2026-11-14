# Phase 7: Measuring Firmware and Board Link - Pattern Map

**Mapped:** 2026-11-14
**Files analyzed:** 22 new/modified
**Analogs found:** 18 / 22

All analog paths below were checked against `git ls-files` (tracked). `prototype/` copies of sim_bus exist but `components/sim_bus/` is the live tree; use that. Line numbers refer to the files as read on 2026-11-14.

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match |
|---|---|---|---|---|
| `internal/apperr/codes.go` (add `board_unreachable` ExitInfra, `measurement_invalid` ExitFailed) | config/registry | n/a | itself, lines 10-90 | exact |
| `internal/analyze/recording/recording.go` (`Spans()` G-WR-03 fix, add `CmdDuty`) | model | transform | itself, lines 526-548 | exact |
| `internal/analyze/measure/measure.go` (`Board.Segment` seam, `Run` loop) | service | request-response | itself, lines 27-94 | exact |
| `internal/analyze/measure/fakeboard.go` (`Segment` = SetDuty+Hold fused) | service | transform | itself, lines 45-78 | exact |
| `internal/analyze/measure/native.go` (NativeBoard) | service | event-driven/streaming | `fakeboard.go` (interface), `internal/apiclient/probe.go` (transport, clock use) | role-match |
| `internal/analyze/measure/lines.go` (sample/event line parser) | utility | transform | `internal/bus/codec.go` + `protocol/vectors/frames.tsv` (vector-driven parser) | role-match |
| `internal/analyze/measure/gaps.go` (`CheckGaps`) | utility | transform | `internal/analyze/recording/recording.go` (Gaps) | partial |
| `internal/analyze/measure/preflight.go` | service | request-response | `internal/analyze/measure/measure.go` (`PlanError`/ruleError) | partial |
| `internal/apiclient/{transport,messages,conn}.go` | service | streaming/request-response | `internal/apiclient/probe.go` (split of it) | exact |
| `internal/cli/analyze_run.go` (`RunCmd`) | controller | request-response | `internal/cli/analyze.go` `SimulateCmd` (46-93), `analyze_fit.go` | exact |
| `internal/cli/analyze.go` (register `Run RunCmd` in `FanAnalyzeCmd`) | controller | n/a | itself, lines 24-29 | exact |
| `internal/analyze/compare/metrics.go:116` (G-WR-03 consumer) | utility | transform | itself | exact |
| `components/sim_bus/sensor.py` + `sim_sensor.{h,cpp}` (`mode: count`) | component | event-driven | `sensor.py` typed_schema, `SimValueSensor` | exact |
| `analyze/firmware/components/fan_meter/{__init__.py,fan_meter.*,backend_*.cpp}` | component | event-driven | `components/sim_bus/{__init__,output,sensor}.py` + `sim_bus.{h,cpp}` | role-match |
| `analyze/firmware/components/fan_meter/meter_core.h` | utility (portable C++) | event-driven | `components/sim_bus/sim_protocol.h` | exact |
| `tests/cpp/test_meter_core.cpp` + `Makefile` `test-cpp` | test | transform | `tests/cpp/test_protocol.cpp`, `test_txcap.cpp` | exact |
| `analyze/firmware/vectors/meter_lines.tsv` | test data | transform | `protocol/vectors/frames.tsv` | exact |
| `analyze/firmware/meter-{common,c6,host}.yaml` | config | n/a | `examples/rev33.yaml`, `e2e/testdata/with-ledc.yaml` | role-match |
| `analyze/firmware/build.sh`, `Makefile` `analyze-firmware` | utility | batch | `internal/fwbuild/fwbuild.go` (docker flags), `Makefile:48-51` `test-cpp-image` | role-match |
| `analyze/firmware/secrets.example.yaml`, `analyze/README.md` | config/doc | n/a | `.gitignore:7` (secrets.yaml already ignored) | partial |
| Go tests: apiclient fake Noise server, config lint, pin-drift, G-WR-03 regression | test | request-response | `internal/apiclient/probe_test.go` (`responder`), `internal/fwbuild/lint_test.go` | exact |
| `e2e/` contract + ANLZ-07 host leg | test | request-response | `e2e/harness_test.go`, `e2e/rev33_test.go`, `tests/silbench.py`, `e2e/api_client.py` | role-match |

## Pattern Assignments

### `internal/apperr/codes.go` (registry)

Add in the same commit as the first call site (`TestRegistryMatchesCallSites` fails otherwise). Style, lines 10-13 and 45-46:
```go
var Registry = map[string]int{
	// Exit 1: ...
	"already_running": ExitFailed,
	...
	// Exit 2: infrastructure
	"api_identity_mismatch": ExitInfra,
```
Add `"measurement_invalid": ExitFailed` (alphabetical in the exit-1 block) and `"board_unreachable": ExitInfra` (exit-2 block). Call sites use literal codes: `apperr.Failed("code", msg, map[string]any{...})` / `apperr.Infra(...)` (see `analyze_fit.go:51,53`). A non-literal code fails the test.

### `internal/analyze/recording/recording.go` Spans (G-WR-03, D-12)

Current (lines 528-546): `out[i] = Span{Seg: c.Seg, Role: seg.Role, Duty: c.Duty, ...}`. Change `Duty` to the plan duty `seg.Duty`, add field `CmdDuty float64` = `c.Duty`. `Script()` (554-561) keeps `Cmd.Duty` (applied duty) for replay. Consumers named in RESEARCH Q8: `compare/metrics.go:116`, `fit/curves.go:56,59,169,320,331`, `report.go:354,359`. Regression test: quantise every cmd duty to 1/2047 in a Phase 6 fixture (see `measure/fixtures_test.go`) and assert same metric names and count (36).

### `internal/analyze/measure/measure.go` + `fakeboard.go` (Board seam, D-13)

Analog: current seam, `measure.go:27-36` and `Run` loop 68-89:
```go
type Board interface {
	SetDuty(ctx context.Context, duty float64) (time.Duration, error)
	Hold(ctx context.Context, d time.Duration) ([]recording.Sample, error)
	Info() BoardInfo
}
...
t, err := b.SetDuty(ctx, seg.Duty)
if err := rw.Cmd(recording.Cmd{Seg: i, T: t.Microseconds(), Duty: seg.Duty}); err != nil { ... }
dwell := time.Duration(math.Round(seg.DwellS*1e3)) * time.Millisecond
samples, err := b.Hold(ctx, dwell)
```
Replace with RESEARCH Q8 `Segment(ctx, seg SegmentSpec, next *SegmentSpec) (Effect, []recording.Sample, error)`; `Run` writes `Cmd{Seg: i, T: eff.T.Microseconds(), Duty: eff.Applied}`. Keep the error wrapping `fmt.Errorf("segment %d: %w", i, err)`, the validation-before-first-byte order (periodMS, `recording.ValidatePlan`, `NewWriter`), and the file-doc rule that `measure.go` names no board implementation (`TestRunnerNamesNoBoardImplementation`).

`FakeBoard.Segment`: body is `SetDuty` (45-49) followed by `Hold` (53-78) unchanged; return `Applied: seg.Duty`. Optionally add the 11-bit quantiser. Rewrite `TestRunUsesOnlyTheBoardInterface` and `scriptBoard` in `measure_test.go` (lines 68+).

### `internal/analyze/measure/native.go` (NativeBoard)

Analog for clock discipline: `probe.go:83-104`:
```go
actx, cancel := clock.WithTimeout(ctx, clk, AttemptTimeout)
defer cancel()
conn, err := (&net.Dialer{}).DialContext(actx, "tcp", addr)
...
defer context.AfterFunc(actx, func() { _ = conn.Close() })()
_ = conn.SetDeadline(clk.Deadline(AttemptTimeout))
```
The wall-clock lint (`internal/lint/wallclock_test.go`) bans `time.Now/Sleep/After`, `context.WithTimeout`; use `clock.Clock`. Device time comes only from device-stamped lines. `Info()` mirrors `FakeBoard.Info` (`fakeboard.go:81-84`) filled from the firmware info text and DeviceInfo. Error mapping: `probe.go:106-123` `classify` (ctx error, timeout, EOF, then kind); map dial/stale-stream to `board_unreachable`.

### `internal/apiclient/{transport,messages,conn}.go`

Split `probe.go` (RESEARCH Q4). Reuse verbatim: constants `noisePrologue`, `indicatorNoise`, `keyLen` (41-46); handshake setup (130-139); first frame write (146-151); server hello and handshake answer parsing (155-182); encrypt/decrypt frame pattern (184-198: 2-byte BE type, 2-byte BE length, then payload, `csW.Encrypt(nil, nil, plain)`). Error type pattern `ProbeError{Kind,Msg}` with `perr()` (68-78), kinds at 33-39, key never in errors. `Probe` stays a thin user; `probe_test.go` must stay green. Test analog: `probe_test.go` `responder` fake Noise server (lines 18-25, `testKey`), extended with long-lived reads, Ping, and golden bytes from RESEARCH Q4 (e.g. ButtonCommand `0d78563412`).

### `internal/cli/analyze_run.go` (RunCmd)

Analog: `SimulateCmd` (`analyze.go:32-93`) and `FitCmd` (`analyze_fit.go:16-98`). Struct tags:
```go
type SimulateCmd struct {
	Plan     string `name:"plan" default:"default" help:"..."`
	SampleMS int    `name:"sample-ms" default:"100" help:"..."`
	Out      string `required:"" name:"out" help:"..."`
}
```
Pattern in `Run(env *runEnv)`: refuse out-equals-input first (`checkOutNotInput(c.Out, outInput{"plan", c.Plan})`, lines 51-57), load inputs (`fanlib.LoadFile` + `fanFileError`), `measure.ResolvePlan` + `planError(err)`, run into `bytes.Buffer`, map `*measure.PlanError` to `planError`, other errors to `apperr.Infra(...)`, `writeFileAtomic(c.Out, buf.Bytes())` with `output_write_failed`, then `env.result = map[string]any{...}` and a one-line summary on `env.stderr`. For the invalid-gap case write `<out>.invalid` and return `apperr.Failed("measurement_invalid", ..., details)`. Register in `FanAnalyzeCmd` (`analyze.go:24-29`): `Run RunCmd \`cmd:"" help:"..."\``. Note the doc comment at line 22-23 ("None of them connects to an instance") must be amended. Key: env `SIL_BENCH_KEY` / `--key-file`; never echo.

### `components/sim_bus/sensor.py` (`mode: count`)

Analog: `sensor.py:18-30` typed_schema; add a third mode:
```python
MODE_COUNT = "count"
SimCountSensor = sim_bus_ns.class_("SimCountSensor", sensor.Sensor, cg.Component)
MODE_COUNT: sensor.sensor_schema(SimCountSensor)
    .extend(CHILD_SCHEMA).extend(cv.COMPONENT_SCHEMA)
    .extend({cv.Optional("ppr", default=2): cv.positive_int}),
```
C++: follow `SimValueSensor` (`sim_sensor.h:36-41`: `Sensor, Component, SimChild`, `direction() "in"`, `dump_config`, `on_value`), integrating rate over `micros()`; reset on `on_connected`/`on_disconnected` like `SimSensor::reset_window_` (21-24). Keep sim-bus protocol unchanged.

### `analyze/firmware/components/fan_meter/` (C++/Python component)

Python codegen analogs: `components/sim_bus/__init__.py`, `output.py`, `sensor.py` (`CHILD_SCHEMA`, `register_child`, `cv.COMPONENT_SCHEMA`, `await cg.register_component`). `meter_core.h` follows `components/sim_bus/sim_protocol.h` (header-only, no ESPHome includes, callback-driven). The directory must not hold test `.cpp` files (ESPHome compiles every `.cpp` under components; see `test_txcap.cpp` header comment). C6 backend code excerpts come from RESEARCH Pattern 1 (no in-repo analog: no existing IDF/PCNT code).

### `tests/cpp/test_meter_core.cpp`, `Makefile`, `meter_lines.tsv`

Analog: `Makefile:41-46`:
```make
test-cpp:
	@set -e; d=$$(mktemp -d); trap 'rm -rf "$$d"' EXIT; \
	$(CXX) $(CPP_TEST_FLAGS) -Icomponents/sim_bus -o "$$d/test_protocol" tests/cpp/test_protocol.cpp; \
	"$$d/test_protocol" protocol/vectors/frames.tsv; \
```
Add a compile/run pair with `-Ianalyze/firmware/components/fan_meter` taking `analyze/firmware/vectors/meter_lines.tsv`, and mirror it in `test-cpp-image` (lines 48-51). Test style (`test_txcap.cpp`): `check(ok, name, why)` counters `g_passed/g_failed`, `alarm(20)`, stub clock, no sleeping. The same TSV is read by a Go test in `measure` (as `internal/bus/codec_test.go` reads `frames.tsv`).

### `analyze/firmware/meter-*.yaml`, `build.sh`, `make analyze-firmware`

YAML analogs: `examples/rev33.yaml` (substitutions, `external_components` local, sim_bus outputs), `e2e/testdata/with-ledc.yaml`. Note `fwbuild.LintConfig` bans `wifi/ledc/esp32/pulse_counter/ota/json`; `meter-c6.yaml` is therefore never passed to `sil up`/`fwbuild`, only `meter-host.yaml` is (it must carry `sil_name`, `sil_mac`, `sil_port`). Build script docker flags: copy from `internal/fwbuild/fwbuild.go` (image constant line 36 `Image = "ghcr.io/esphome/esphome:2026.10.1@sha256:eab8..."`, `--pull=never`, `--user uid:gid`, `-e HOME=/cache/home`, `-e ESPHOME_DATA_DIR=/build/data`, `-e ESPHOME_NOGITIGNORE=1`) and the `docker run --rm --pull=never --user "$$(id -u):$$(id -g)"` form at `Makefile:49-50`. `.gitignore:7` already ignores `secrets.yaml`; add `!secrets.example.yaml` only if a pattern ignores it.

### Go config-lint / pin-drift tests

Analog: `internal/fwbuild/lint_test.go` and `testdata/resolved-example.yaml` (YAML parsing with `go.yaml.in/yaml/v3`). Pin-drift must use `git -C ../wifi-fancontroller show <ref>:hardware-rev-4.0a.yaml` (refs `dev`, then `claude/feature-rev-4-0-network-modes`) against the committed `pins-rev4.0b.golden`, skipping only if git/repo/refs are absent (RESEARCH Pitfalls 1, 2). Note D-06 names the C-sample file; RESEARCH shows the B-sample uses 4.0a, to be confirmed by spike S0.

### e2e contract / ANLZ-07

Analogs: `e2e/harness_test.go` (`sil up` helper, build tags `sil_e2e`), `e2e/rev33_test.go`, `tests/silbench.py` (instance key from `sil status` `st["api"]["key"]`), `e2e/api_client.py`. Contract test dials the host firmware with the new Go client and runs `NativeBoard` + `measure.Run`; a short plan file for the contract test, the full 1205 s `default` plan only in an opt-in target. Bench-gated tests skip when `SIL_BENCH_DEVICE` is unset.

## Shared Patterns

### Error codes and JSON results
**Source:** `internal/apperr/codes.go`, `internal/cli/analyze_fit.go:51-60`
**Apply to:** `analyze_run.go`, `native.go`, `preflight.go`, `gaps.go`. `apperr.Failed`/`apperr.Infra` with literal codes registered in `Registry`; machine output in `env.result`, human lines on `env.stderr`; file writes via `writeFileAtomic`.

### Injected clock (wall-clock lint)
**Source:** `internal/apiclient/probe.go:87,97`
**Apply to:** `conn.go`, `native.go`, `analyze_run.go`. Use `clock.WithTimeout(ctx, clk, d)` and `clk.Deadline(d)`; never `time.Now/Sleep/After`.

### Secret hygiene
**Source:** `probe.go:68` ("The key never appears in it"), `scrub()` (125), `fwbuild.cleanOutput`
**Apply to:** all Go files touching the key or address, recordings, spike logs, fixtures under `testdata/real/`.

### Strict, located errors for new config
**Source:** `fanlib.LocateTOMLError`, plan TOML in `measure/plan.go`
**Apply to:** any new TOML (gap limits stay flags; no new file expected).

### Vector-driven cross-language conformance
**Source:** `protocol/vectors/frames.tsv` read by `tests/cpp/test_protocol.cpp` and `internal/bus/codec_test.go`
**Apply to:** `meter_lines.tsv` (C++ formatter and Go parser) and apiclient golden bytes.

## No Analog Found

| File | Role | Data Flow | Reason |
|---|---|---|---|
| ESP-IDF PCNT/ledc/esp_timer backend (`backend_pcnt.cpp`) | component | event-driven | No IDF-native code in repo; use RESEARCH Pattern 1 excerpts (verified against IDF 5.5.6) |
| `internal/analyze/measure/gaps.go` rules | utility | transform | New policy; build from RESEARCH Q10 over `Recording.Gaps` |
| `analyze/README.md`, `secrets.example.yaml` | doc/config | n/a | No existing bench docs; follow D-02/D-03 |
| Real-fan fixtures `testdata/real/` | test data | n/a | First real data; scrub address, key, MAC |

## Metadata

**Analog search scope:** `internal/analyze/*`, `internal/apiclient`, `internal/cli`, `internal/apperr`, `internal/fwbuild`, `components/sim_bus`, `tests/cpp`, `Makefile`, `protocol/`, `e2e/`
**Files scanned:** ~230 tracked files listed, 9 read in full or in part
**Pattern extraction date:** 2026-11-14
