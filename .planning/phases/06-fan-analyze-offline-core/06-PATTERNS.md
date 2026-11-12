# Phase 6: fan-analyze Offline Core - Pattern Map

**Mapped:** 2026-11-12 (paths aligned with plans 06-01..06-08 after plan check; the plans are authoritative)
**Files analyzed:** 22 new/modified (plus their _test.go files)
**Analogs found:** 19 / 22 (all analog paths verified git-tracked)

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|-------------------|------|-----------|----------------|---------------|
| `internal/model/plant.go` (+`Pulses()`), `tach.go` (+`total`) | model | transform | same file, `g.pulses += kept` (plant.go:232) | exact (edit) |
| `internal/model/tach.go` / `engine.go` (export Tick/FrameStep/SampleStep) | config | n/a | `internal/engine/engine.go:32-36`, `model/tach.go:6-17` consts | exact |
| `internal/replay/replay.go` | service | batch/transform | `internal/engine/engine_test.go:338-420` (`model.Step` reference loop) + engine tick loop | role-match |
| `internal/engine/replay_equivalence_test.go` (SC2, package engine; 06-03) | test | event-driven | `internal/engine/engine_test.go` (`newHarness`, `advanceTo`, `setDuty`) | exact |
| `internal/replay/replay_test.go` (external package `replay_test`; 06-03), `internal/model/pulses_test.go` (06-03) | test | transform | `internal/engine/engine_test.go:338-420`, `internal/model/tach_test.go`, `faults_tach_test.go` | role-match |
| `internal/fanlib/fanlib.go` (+`Parse`, `LoadFile` in 06-01; +`LocateTOMLError` in 06-02) | utility | file-I/O | `internal/fanlib/fanlib.go:76-150` (`Load`/`loadFrom`), `:180-196` (`decodeError`) | exact (edit) |
| `internal/fanlib/marshal.go` (`Marshal`, text/template) | utility | transform | `fans/arctic-p12-pwm-pst.toml` (output shape), `fanlib/v2.go` (`validateV2` rules) | partial |
| `internal/analyze/recording/recording.go` (+`recording_test.go`) | model/utility | file-I/O, streaming | `fanlib.Error` + `decodeError` (located errors); `internal/bus/codec.go` (NDJSON) | role-match |
| `internal/analyze/measure/plan.go` (+`plan_test.go`) | model/config | transform | `fanlib/v2.go:133-136` strict TOML decode | role-match |
| `internal/analyze/measure/measure.go` (Board seam, `Run`), `fakeboard.go` (+`measure_test.go`) | service | request-response | `internal/clock/clock.go` interface + `engine` tick stepping | partial |
| `internal/analyze/estimate/estimate.go` | utility | transform | none (pure numerics) | no analog |
| `internal/analyze/fit/{fit,curves,optimize,identify}.go` (+`fit_test.go`, `identify_test.go`, `recovery_test.go`) | service | batch | none (Nelder-Mead/PAV hand-rolled) | no analog |
| `internal/analyze/compare/{compare,metrics,repeat,tolerance}.go` (+`compare_test.go`, `calibration_test.go`, `fitted_calibration_test.go`) | service | transform | `fanlib` strict TOML + `apperr` | partial |
| `internal/analyze/report/{report.go,report.html.tmpl,report.js,report.css}` + `testdata/report.golden.html` | service | transform | `ui/embed.go` `FS()`, `ui/vendor_test.go` | role-match |
| `internal/apperr/codes.go` (+`tolerance_exceeded`, `plan_invalid`, `recording_invalid`, `recording_unreadable`, `output_write_failed`, `library_write_refused`, `tolerance_invalid`) | config | n/a | `codes.go:12-69` | exact |
| `internal/cli/analyze.go` (`FanAnalyzeCmd`, simulate, verify), `analyze_fit.go` (fit), `analyze_report.go` (report), `libguard.go` | controller | request-response | `internal/cli/cli.go` `FansCmd.Run` (570-582), `UpCmd` struct tags | exact |
| `internal/cli/cli.go` (`Execute` resultError sentinel; `CLI` field) | controller | request-response | `cli.go:236-285` | exact (edit) |
| `internal/cli/analyze_test.go`, `analyze_record_test.go`, `analyze_fit_test.go`, `analyze_verify_test.go`, `analyze_report_test.go`, `analyze_chain_test.go` | test | request-response | `internal/cli/cli_test.go` (`Execute` with buffers) | exact |
| `uitest/report_test.go` (offline Chrome check) | test | event-driven | `uitest/harness_test.go` + `cdptest.Launch{Offline:true}` | exact |
| `internal/lint/wallclock_test.go` | test | n/a | no change; analyze code must comply | n/a |

## Pattern Assignments

### `internal/model/plant.go` + `tach.go` (model, transform) - add `Pulses()`

**Analog:** itself. Increment at the same line as the kept-pulse counter.

`plant.go:226-233`:
```go
kept := whole
if hasTach {
	kept = pl.keepPulses(tf, whole)
} else {
	g.ordinal += whole
}
g.pulses += kept
g.gatePulses += kept
```
Add `total int64` to `Tach` (tach.go:20-36, next to `pulses`), `g.total += kept` after `g.pulses += kept`, and
`func (pl *Plant) Pulses() int64 { return pl.tach.total }` beside `Reading()` (plant.go:327,
`func (pl *Plant) Reading() (rpm float64, ok bool) { return pl.tach.reading, pl.tach.haveReading }`).
Ideal-tach fans (`Tach.PPR == 0`) have no count: `simulate` refuses them with `invalid_argument`.

**Shared constants:** `engine.go:32-36` declares `tick = 10ms`, `rpmFrameStep = 50ms`, `sampleStep = 100ms`
(unexported). Export `model.Tick/FrameStep/SampleStep` (style of `model/tach.go:6-17`, documented const block) and
make the engine names aliases. Replay uses the model names.

---

### `internal/replay/replay.go` (service, transform)

**Analog:** engine tick loop + reference loop in `internal/engine/engine_test.go:338-370`. Plain loop, no clock, no goroutines.
Replay drives `model.NewPlant(params, port, seed)`; `Step(duty, dt)` per tick; `Frame()` at 10 ms + k*50 ms; sample every 100 ms.
A command applies to the first step starting at or after it (RESEARCH Finding 8). Verify clones params with `Tach.NoiseRPM = 0`
(`Params.Clone()`, `model/fan.go:57`).

---

### `internal/engine/replay_equivalence_test.go` (test, event-driven) - SC2

**Analog:** `internal/engine/engine_test.go` harness (`newHarness` :252, `h.setDuty` :1312, `h.advanceTo` :1304, `h.fw.rpmFrames`).

```go
func (h *harness) advanceTo(d time.Duration) {
	h.t.Helper()
	target := h.eng.Snapshot().SimTime + d
	h.clk.Advance(d)
	waitUntil(h.t, fmt.Sprintf("SimTime == %v", target), func() bool { return h.eng.Snapshot().SimTime == target })
}
func (h *harness) setDuty(n int, duty float64) {
	h.t.Helper()
	h.out(fmt.Sprintf("port%d.duty", n), duty)
	waitUntil(h.t, fmt.Sprintf("port%d duty %v", n, duty), func() bool { return h.eng.Snapshot().Ports[n-1].Duty == duty })
}
```
Caveat: `main_test.go:14-25` `TestMain` sets `SIL_FAN_DIR` to `testdata/fans-v0.1.0`. Build `PortConfig` from
`fanlib.LoadFile("../../fans/arctic-p12-pwm-pst.toml")` (new) or a literal; `startEngine` uses seed 0, so 06-03's `newEquivalenceHarness` (modelled on `newSeededHarness`) sets seed 7 on port 1. Compare engine frames
(`rpmFrames("port1.rpm")`, `GetInt("t")`) to `replay.Run` bit-for-bit. Test lives in package `engine` (analyze must never import engine).

---

### `internal/fanlib/fanlib.go` (utility, file-I/O) - `LoadFile` / `Parse` (edit, no new file)

**Analog:** `internal/fanlib/fanlib.go:76-150`. Wrap, do not fork, the strict loader.

```go
const maxFileBytes = 64 << 10
...
data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
if len(data) > maxFileBytes {
	return model.Params{}, &Error{File: file, Msg: "file is larger than 64 KiB"}
}
var probe struct{ Schema *int `toml:"schema"` }
if err := toml.Unmarshal(data, &probe); err != nil {
	return model.Params{}, decodeError(file, err)
}
```
Refactor `loadFrom` into `Parse(file string, data []byte)` (probe + schema dispatch) and have `loadFrom` and `LoadFile(path)` call it;
label = the path. Error type `fanlib.Error{File, Line, Col, Key, Msg}` rendering `file:line:col: msg` (fanlib.go:49-62).

### `internal/fanlib/marshal.go` (utility, transform) - `Marshal`

**Analog:** output shape of `fans/arctic-p12-pwm-pst.toml` (tables `[sources] [stop] [start] [dynamics] [curve.up] [curve.down] [tach] [datasheet] [measured] [provenance]`,
inline comments for provenance) and the rules in `v2.go:133-` `validateV2` (every present value has exactly one provenance entry; `coast_tau_s` required;
`start.duty >= stop.duty`; `stop.duty = 0` requires first `curve.up` point at duty 0 with rpm > 0). Use `text/template`; print floats via
`strconv.FormatFloat(x, 'g', -1, 64)`. Optional tables type in `v2.go:95-114`:
```go
type rawV2Measured struct { Date, Board, ESPHome, RecordingSHA256, Tolerance *string ... }
```
Tests follow `v2_test.go:14-50` (a `v2base` const, derive cases by replacing one line); round-trip test is `reflect.DeepEqual(Load(Marshal(p)), canonical(p))` plus byte idempotence.

---

### `internal/analyze/recording/recording.go` (utility, file-I/O) - strict NDJSON reader/writer

**Analog (errors):** `fanlib.Error` with `File, Line` and `decodeError` (fanlib.go:180-196) - emit `file:line: msg` and wrap into
`apperr.Infra("recording_invalid", msg, map[string]any{"file":..., "line":...})`.
**Analog (NDJSON framing):** `internal/bus/codec.go` (one object per line, caps). Use `json.Decoder.DisallowUnknownFields`, line cap 1 MiB, file cap 64 MiB,
sha256 of raw bytes computed in the reader. Format per RESEARCH "Recording format".

### `internal/analyze/measure/plan.go` (config, transform)

**Analog:** `fanlib/v2.go:133-136`
```go
var raw rawV2
dec := toml.NewDecoder(bytes.NewReader(data))
dec.DisallowUnknownFields()
if err := dec.Decode(&raw); err != nil {
	return model.Params{}, decodeError(file, err)
}
```
Same for `--plan` and `--tolerance` TOML (`compare/tolerance.go` reuses). `decodeError` is unexported: 06-02 exports the wrapper `fanlib.LocateTOMLError(file, err)` rather than copying.

### `internal/analyze/measure/{measure,fakeboard}.go` (service) - `Board`, `Run` in measure.go; `FakeBoard` in fakeboard.go

**Analog:** `internal/clock/clock.go` (small interface + real/manual impls) for the `Board` seam. No wall clock: lint bans `time.Now/Sleep/After/NewTimer/...`
(`internal/lint/wallclock_test.go:22-24`). FakeBoard keeps a `time.Duration` virtual time (D-26), steps `model.Plant` at `model.Tick`, emits a sample each period.
`time.Duration` type use is fine; only the banned funcs are not. Runner takes `clock.Clock` only if it needs to wait (real boards).
Timing rule (06-02): `recording.ValidateSamplePeriod` and `recording.ValidatePlan` are the one rule set (period 10..10000 ms and a multiple of `model.Tick`; dwell a multiple of `model.Tick` and at least one period) used by `ResolvePlan`, `LoadPlanFile`, `measure.Run`, the reader and `NewFakeBoard`.

### `internal/analyze/report/report.go` (service, transform) - with `report.html.tmpl`, `report.js`, `report.css`

**Analog:** `ui/embed.go` and `ui/vendor_test.go`.
```go
func FS() fs.FS { sub, _ := fs.Sub(webFS, "web"); return sub }   // ui/embed.go:14
```
Read `fs.ReadFile(ui.FS(), "vendor/uPlot.iife.min.js")`, `"vendor/uPlot.min.css"`, `"vendor/LICENSE.uplot"`; strip the leading
`/*! https://github.com/leeoniya/uPlot (v1.6.32) */` banner so no `http` remains (vendored files stay hash-pinned by `ui/vendor_test.go`).
No existing golden-file helper in the repo (grep for `-update`/golden found none): define a small `flag.Bool("update", ...)` pattern in the report test.
`html/template` for every file-derived string; data via `encoding/json` in `<script type="application/json">`.

### `internal/apperr/codes.go` (config)

**Analog:** `codes.go:12-69`. Add with a literal call site each (registry test requires it):
```go
"fan_toml_invalid": ExitFailed,      // existing precedent, class 1
"run_file_unreadable": ExitInfra,    // existing precedent, class 2
```
New: `tolerance_exceeded`, `plan_invalid`, `tolerance_invalid`, `library_write_refused`: ExitFailed; `recording_invalid` (user's exit-2 intent, one-line comment on the deviation),
`recording_unreadable`, `output_write_failed`: ExitInfra. `codes_test.go` `TestRegistryMatchesCallSites` fails on any unused code.

### `internal/cli/analyze.go` (controller, request-response)

**Analog:** `cli.go:48-62` grammar + `FansCmd.Run` (570-582). Add `FanAnalyze FanAnalyzeCmd \`cmd:"" name:"fan-analyze" help:"..."\`` to `CLI`, with sub-structs (simulate and verify in `analyze.go`, fit in `analyze_fit.go`, report in `analyze_report.go`; the library guard in `libguard.go`):
```go
type StatusCmd struct {
	Name string `arg:"" optional:"" help:"..."`
}
func (c *FansCmd) Run(env *runEnv) error {
	...
	env.result = res          // one JSON value on stdout
	writeFansSummary(env.stderr, res, c.Verbose)  // human text on stderr
	return nil
}
```
Flags per `UpCmd` tags (`name:"seed"`, `*uint64` for optional seed). Commands need no `connect()`, run dir or socket. Errors: `apperr.Failed("invalid_argument", msg, detail)`.

### `internal/cli/cli.go` `Execute` (edit) - verdict on failure

**Analog:** `cli.go:274-279`
```go
if err := kctx.Run(); err != nil {
	return fail(stdout, stderr, err)
}
```
Replace per RESEARCH Code Examples (`resultError` sentinel: write `env.result` via `writeJSON`, one-line stderr, `apperr.ExitCode(re.err)`). `writeJSON` (cli.go:~305) is the single stdout writer.

### Tests: `internal/cli/analyze_test.go` (and the other `internal/cli/analyze_*_test.go` files)
**Analog:** `internal/cli/cli_test.go` (`Execute(args, &out, &errb)`; assert stdout is exactly one JSON value and exit code). Cases: failing verify exit 1 `pass:false`; corrupt recording exit 2 `recording_invalid`. Recordings in tests that assert a verify outcome use seeds 21 and up (D-30).

### `uitest/report_test.go` (test, event-driven)
**Analog:** `uitest/harness_test.go` - `//go:build sil_ui`, `cdptest.Launch(ctx, sysClock, cdptest.LaunchOptions{Offline: true, ...})`, `clock.WithTimeout`. Open `file://` report, `Page.WaitFor`, assert every `Page.Requests()` entry is the report's own `file://` URL (no network request) and `Page.ConsoleErrors()` is empty (06-07 Task 3).

## Shared Patterns

### Strict, located errors
**Source:** `internal/fanlib/fanlib.go:49-62, 180-196`. Apply to plan, tolerance, recording, fan file errors: `file:line[:col]: msg`.

### JSON-only stdout, text on stderr
**Source:** `internal/cli/cli.go:1-14` doc contract and `writeJSON`. Apply to all four verbs; logs via slog to stderr.

### Clock-free, seeded analysis code
**Source:** `internal/lint/wallclock_test.go:22-24` (bans `time.Now/Since/Until/Sleep/After/AfterFunc/Tick/NewTimer/NewTicker`, `context.WithTimeout/Deadline`). Apply to every `internal/analyze/*`, `internal/replay`. No `time` stamps in report or recording output; no global rand.

### Dependency direction
`analyze` imports `model`, `fanlib`, `replay`, `clock`, `ui`; never `engine` or `supervisor`.

### Tracked-source note
All analog paths above are tracked (checked via `git ls-files`). `.gsd/` is untracked and not used.

## No Analog Found

| File | Role | Data Flow | Reason |
|------|------|-----------|--------|
| `internal/analyze/estimate/estimate.go` | utility | transform | No numeric/estimation code exists; use RESEARCH Pattern 1 |
| `internal/analyze/fit/{fit,curves,optimize,identify}.go` | service | batch | No optimiser or isotonic code; RESEARCH Pattern 2 (hand-rolled PAV, Nelder-Mead), Finding 7 (flatness) |
| `internal/analyze/compare/{metrics,repeat}.go` metric logic | service | transform | Only TOML/apperr plumbing has analogs; metrics from RESEARCH Findings 3-5 and D-28 |
| Golden-file helper | test | file-I/O | No golden pattern in repo; new `-update` flag |
| Library-write guard (`internal/cli/libguard.go`) | utility | file-I/O | Uses `fanlib.EnvFanDir` (fanlib.go:32) and `fans/embed.go` location walk; new code per RESEARCH section 11 |

## Metadata

**Analog search scope:** internal/{model,engine,fanlib,cli,apperr,clock,bus,lint,cdptest}, ui, uitest, fans, testdata
**Files scanned:** ~150 tracked files listed, ~12 read
**Pattern extraction date:** 2026-11-12
