# Phase 5: Fault Injection - Pattern Map

**Mapped:** 2026-11-12
**Files analyzed:** 30 (new and modified)
**Analogs found:** 30 / 30 (all analogs are git-tracked source, checked against `git ls-files`)

Line numbers refer to the tree at commit 55a34b2. All paths are relative to `/home/claude/esphome-sil`.

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|-------------------|------|-----------|----------------|---------------|
| `internal/model/faults.go` (new) | model (table + pure overlay) | transform | `internal/model/fan.go` (Params/advance), `internal/control/operations.go` (table is identity) | role-match |
| `internal/model/plant.go` (edit) | model | transform | itself (`stepIdeal`/`stepTach` seams) | exact |
| `internal/model/noise.go` (edit) | utility | transform | itself (`z`, `mix`, `unit`) | exact |
| `internal/model/derive.go` (edit) | utility | transform | itself (`Outputs`) | exact |
| `internal/model/tach.go` (edit) | model | transform | itself (`Tach` accumulator) | exact |
| `internal/model/faults_test.go` (new) | test | transform | `internal/model/startstop_test.go`, `tach_test.go` (`tickPatterns`) | exact |
| `internal/engine/engine.go` (edit) | service (actor) | event-driven | itself (`Change`, `handleApply`, `stopped`, `build`) | exact |
| `internal/events/events.go` (edit) | service (broker) | pub-sub | itself (sample ring in `Publish`) | exact |
| `internal/control/operations.go` (edit) | route table | request-response | rows `set`, `fans`, `history` + `opSet` | exact |
| `internal/control/control.go` (edit) | model (types) + client | request-response | `SetRequest`/`SetResult`, `Client.Set`, `Client.Fans` | exact |
| `internal/supervisor/supervisor.go` (edit) | service | request-response | `Set` (extract `applyChange`) | exact |
| `internal/supervisor/faults.go` (new) | service | request-response | `parseSet` + `buttonErr` + `Set` in `supervisor.go` | exact |
| `internal/supervisor/history.go` (edit) | service | request-response | itself | exact |
| `internal/apperr/codes.go` (edit) | config (registry) | n/a | itself (`unknown_fan`) | exact |
| `internal/cli/cli.go` (edit) | controller (CLI) | request-response | `SetCmd` + `SetCmd.Run` | exact |
| test fakes: `control_test.go`, `cli_test.go`, `web/guard_test.go`, `uitest/bench_test.go` (edit) | test | request-response | existing fakes in the same files | exact |
| `ui/web/js/api.js` (edit) | utility (client) | request-response | itself (`OPS`) | exact |
| `ui/web/js/store.js` (edit) | store | event-driven | itself (`apply` switch) | exact |
| `ui/web/js/app.js` (edit) | controller | event-driven | itself (`KINDS`, `join.held`) | exact |
| `ui/web/js/plot.js` (edit) | component | streaming | itself (`hooks.drawAxes`, `channelColor`) | exact |
| `ui/web/js/faults.js` (new) | component | request-response | `ui/web/js/inputs.js` (`initFanSelects`, `changeFan`) | role-match |
| `ui/web/index.html`, `ui/web/app.css` (edit) | component/config | n/a | `<template id="port-panel">`, `select.fan`, `input.dirty`, `.error` rules | exact |
| `e2e/faults_test.go` (new) | test | request-response | `e2e/restart_test.go` | role-match |
| `uitest/faults_test.go` (new) | test | event-driven | `uitest/inputs_test.go` | role-match |

## Pattern Assignments

### `internal/model/plant.go` (model, transform) - the overlay seams

**Analog:** itself. The three `advance(...)` call sites are `plant.go:65`, `:72`, `:91`. Replace each by `pl.advance(state, duty, dt)`; the wrapper is a pure function of `(pl.params, pl.eff, pl.faults, state, duty, dt)`.

**Ideal-tach seam** (lines 63-79): the second `advance` on `start` is the gate-edge partial area; it stays correct because the wrapper is pure.
```go
func (pl *Plant) stepIdeal(duty float64, dt time.Duration) {
	t0, start := pl.t, pl.state
	next, in := advance(pl.params, start, duty, dt)
	...
	for g.gateEnd <= pl.t {
		_, part := advance(pl.params, start, duty, g.gateEnd-t0)
		g.reading = (g.gateArea + part.Area - c) / TachGate.Seconds()
```

**Pulse-tach seam** (lines 85-116): the tach faults hook where the phase accumulator feeds pulses.
```go
ppr := float64(pl.params.Tach.PPR)                 // wrong_ppr overrides this
...
g.phase += max(area, 0) / 60 * ppr
n := math.Floor(g.phase + pulseEps)
g.phase -= n
g.pulses += int64(n)                               // tach_dead / intermittent: add fewer or 0
g.gatePulses += int64(n)
```
Frame/Current/Reading (lines 142-174) read only the accumulator, so a fault applied at the accumulator reaches all readers (Pitfall 3).

**Copy rules:** `Plant` clones params in `NewPlant` (`plant.go:38-41`) and never edits them; keep that. Healthy path must stay bit-identical (doc comment lines 13-18): `SetFaults(healthy)` stores `eff = params`, skip the tach scale multiply when the scale is 1. `Initial(p)` returns `Running: p.BelowMin == "hold"` (`fan.go`), so stuck/unplugged force `Running=false` and leaving restores `Initial(pl.params)` (Pitfall 2).

---

### `internal/model/noise.go` (utility, transform)

**Analog:** itself. Add `dropU(seed, port, ordinal)` with its own domain constant, reusing `mix`/`unit`.

**Keyed hash to copy** (lines 33-41):
```go
func z(seed uint64, port int, bucket int64) float64 {
	k := mix(seed ^ bits.RotateLeft64(uint64(port)*0xa24baed4963ee407, 17) ^ uint64(bucket)*0x9fb21c651e98df25)
	s := 0.0
	for i := 0; i < 4; i++ {
		k = mix(k)
		s += unit(k) - 0.5
	}
	return s * math.Sqrt(3)
}
```
New function: same `seed ^ port-rotate` prefix, XOR a new domain constant, key on the pulse ordinal, return `unit(mix(k))`. No `math/rand` (lint `checkGlobalRand`). Never touch `z`, so tach-noise values do not move.

---

### `internal/model/derive.go` (utility, transform)

**Analog:** itself, `Outputs` (lines 25-32):
```go
func (pl *Plant) Outputs() (airflowM3h, powerW float64, ok bool) {
	d := pl.params.Datasheet
	if d == nil {
		return 0, 0, false      // null stays null (04 D-16)
	}
	rpm := pl.Shaft()
	return d.Airflow(rpm), d.Power(rpm), true
}
```
Add branches after the nil check: `unplugged` returns `0, 0, true`; `stuck` returns airflow 0 and `d.PowerW` (locked rotor, D-11, assumption A10).

---

### `internal/model/faults.go` (new: `FaultKinds` table, `Fault`, effective params)

**Analogs:** `internal/control/operations.go:43-72` for the "table is identity" shape and its `init()` consistency check; `internal/model/fan.go` `Params.Clone` and `advance` for the effective-params clone.

**Table + init validation to copy** (operations.go lines 59-72):
```go
func init() {
	names := map[string]bool{}
	for _, op := range Operations {
		...
		if names[op.Name] || patterns[pat] {
			panic("control.Operations: duplicate row " + op.Name + " (" + pat + ")")
		}
```
Do the same for `FaultKinds` (unique kind, contiguous groups, params with `Min <= Default <= Max`, label <= 5 chars). Rows and shapes are in RESEARCH "model.FaultKinds table shape"; `Label` is an addition required by UI-SPEC. `Fault` is immutable after construction; a new map per set/update (Pitfall 7).

---

### `internal/model/faults_test.go` (new test)

**Analogs:** `internal/model/startstop_test.go` (hand-built `Params`, `stepN` helper, lines 8-37) and `internal/model/tach_test.go` `tickPatterns` (line 58; used at 164, 183) for tick-pattern independence.
```go
var ssFan = Params{ Name: "ss", MinDuty: 0.05, StartDuty: 0.10, BelowMin: "stop", ... Curve: Curves{Up: Curve{...}}, StartDelay: 400 * time.Millisecond, CoastTau: 3, Schema: 2 }
func stepN(p Params, s State, duty float64, dt time.Duration, n int) State
```
Include: a `BelowMin: "hold"` fan case, healthy-path bit-identity vs `fan_v010_test.go`, `intermittent` at `loss=0` byte-identical to healthy.

---

### `internal/engine/engine.go` (service, event-driven)

**Analog:** itself.

**Change** (lines 70-78): add the fault field beside `Fans`:
```go
type Change struct {
	Temperature, Humidity *float64
	Fans map[int]PortConfig
	// + Faults []FaultOp
}
```

**handleApply** (lines 841-878): fault branch goes after the `Fans` loop; on a swap emit one `fault` clear per active fault (`Reason: "fan_swap"`) before the `fan` event. Events before `publish()`, `publish()` before the reply:
```go
if pc, ok := op.change.Fans[p.cfg.Port]; ok {
	pc.Port = p.cfg.Port
	p.cfg = pc
	p.plant = model.NewPlant(pc.Fan, pc.Port, e.cfg.Seed)
	e.emit(events.Event{K: "fan", Port: pc.Port, V: pc.FanID})
	e.emitState(p)
	e.emitTach(p, true)
	e.emitLoad(p, true)
}
...
e.publish() // before the reply, so a status read after Apply returned already shows the change
op.reply <- struct{}{}
```
After a fault op also call `e.emitState(p)` and `e.emitLoad(p, false)`.

**Apply** (lines 810-838): keep as a thin wrapper over a new `Do(ctx, Change) (ApplyResult, error)`; `applyOp` gains a result in its reply (today `reply chan struct{}`).

**stopped()** (lines 661-679): add fault clears with `Reason: "engine_stopped"` next to the button release loop, before `e.publish()`:
```go
for _, id := range ButtonIDs {
	if e.buttons[id] {
		e.buttons[id] = false
		e.emit(events.Event{K: "button", ID: id, V: false, Reason: "engine_stopped"})
	}
}
```

**build()** (lines 331-363): add `Faults` to `PortState` (lines 140-151) as a deep copy; `PortState` already carries pointer fields "fresh values per snapshot".

---

### `internal/events/events.go` (service, pub-sub)

**Analog:** itself.

- `Kinds` (line 24): append `"fault"`. `UnknownKind` and `WatchRequest.Validate` read it.
- `Event` (lines 63-80): add `Action` and `Params` fields in the style of `Reason` (omitempty, documented in the field comment). `Reason` already exists, reuse it.
- Sample ring (lines 105-120) and its `Publish` recording (`if ev.K == SampleKind { b.record(ev) }`): add a bounded fault ring plus a `base` fold map in the same `mu` critical section; skeleton is in RESEARCH "Broker fault ring + base fold". `History` returns the fault events in the window and `active_at_start`.
- Tests mirror `internal/events/events_test.go`.

---

### `internal/control/operations.go` (route table, request-response)

**Analog:** rows at lines 51-53 and `opSet` (lines 255-276).

**Rows to add** (LAN true, body-parameter paths, per D-16a and RESEARCH Pattern 5):
```go
{Name: "set", Method: "POST", Path: "/api/v1/set", Transport: "json", CLI: "set temperature=22", LAN: true, handler: opSet},
{Name: "fans", Method: "GET", Path: "/api/v1/fans", Transport: "json", CLI: "fans", LAN: true, handler: opFans},
```
**Handler to copy** (`opSet`): 64 KiB `LimitReader`, `DisallowUnknownFields`, `invalid_argument` with literal codes:
```go
body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
if err != nil {
	reply(w, nil, apperr.Failed("invalid_argument", "cannot read the request body: "+err.Error(), nil))
	return
}
dec := json.NewDecoder(bytes.NewReader(body))
dec.DisallowUnknownFields()
if err := dec.Decode(&req); err != nil {
	reply(w, nil, apperr.Failed("invalid_argument", "bad request body, want ...: "+err.Error(), nil))
	return
}
res, err := c.Set(r.Context(), req)
reply(w, res, err)
```
`opFaults` copies `opFans` (GET, no body). `fault.clear` accepts an empty body like `opSimRestart` (lines 159-172: `len(bytes.TrimSpace(body)) > 0` guard).

---

### `internal/control/control.go` (types + client)

**Analog:** `SetRequest`/`SetResult` (lines 231-238) and `Client.Set`/`Client.Fans` (lines 755-775).
```go
type SetRequest struct { Values map[string]json.RawMessage `json:"values"` }   // params use the same RawMessage trick
func (c *Client) Set(ctx context.Context, r SetRequest) (SetResult, error) {
	body, err := json.Marshal(r)
	if err != nil { return SetResult{}, apperr.Infra("internal", err.Error(), nil) }
	var res SetResult
	if err := c.do(ctx, http.MethodPost, "/api/v1/set", body, &res); err != nil { return SetResult{}, err }
	return res, nil
}
```
Also: three methods on the `Control` interface (line ~492 region), `PortStatus.Faults` (line 139, additive, schema stays 1), `HistoryResult` (line 357) gains `Faults` and an active-at-start list, never null (same rule as `Samples`).

---

### `internal/supervisor/supervisor.go` (extract `applyChange`)

**Analog:** `Set`, lines 1198-1261. Extract the body from `isStopping` to the end into `applyChange(ctx, change, gapKeeps)` with `Set` rewritten on top, as its own no-behaviour-change commit (RESEARCH Pattern 7 has the target code). Invariants to keep verbatim:
```go
s.inMu.Lock()
defer s.inMu.Unlock()
prevIn, prevFans := s.inputs, slices.Clone(s.fans)
rollback := func() { s.inputs = prevIn; copy(s.fans, prevFans) }   // element-wise (F1)
...
actx, acancel := s.withDown(context.WithoutCancel(ctx))
defer acancel()
switch err := s.currentEngine().Apply(actx, change); {
case err == nil:
case errors.Is(err, engine.ErrStopped):
	s.mu.Lock(); gap, stopping := s.engGap, s.stopping; s.mu.Unlock()
	if !gap {
		if stopping || isDown(s.downReq) { rollback(); return ..., errStopping() }   // F2
		rollback()
		return ..., apperr.Infra("engine_failed", "the simulator engine is not running; nothing was applied", nil)
	}
case actx.Err() != nil:   // F6
	rollback(); return ..., errStopping()
default:
	rollback(); return ..., err
}
```
Fault ops differ in one arm: `gap` does not "stand" (nothing recorded). Pinned tests to run under `-race -count=50`: `TestSetRollbackDoesNotRaceSet`, `TestSetInTheShutdownWindowIsStopping`, `TestSetCancelledByShutdownRollsBack`, `TestSetAndSimRestartKeepRecordAndEngineEqual`, `TestSetInARestartGapIsKept` (`supervisor_test.go:561,615,667,705,803`).

---

### `internal/supervisor/faults.go` (new: `SetFault`/`ClearFault`/`Faults` + parse)

**Analogs:** `parseSet` (supervisor.go:1107-1150), `parseNumber` (1080), `buttonErr` (928-942).

**Parse outside `inMu`, sorted keys, literal codes** (parseSet):
```go
return engine.Change{}, nil, apperr.Failed("unknown_key", fmt.Sprintf("unknown key %q; known: %s", k, strings.Join(known, ", ")),
	map[string]any{"key": k, "known": known})
...
v, ok := parseNumber(values[k])
if !ok {
	return ..., apperr.Failed("invalid_argument", fmt.Sprintf("%s needs a finite number, got %s", k, string(values[k])),
		map[string]any{"key": k, "value": string(values[k])})
}
if v < lo || v > hi { ... "value_out_of_range" ... }
```
Reuse `parseNumber` unchanged (accepts a JSON number or a numeric string; rejects NaN/Inf/hex). Bounds come from `model.FaultKinds`, not constants. Bad port: `invalid_argument` with `{port, known}`. Unknown kind: `unknown_fault` (new, see codes below).

**Error mapping at the call site** (buttonErr): a helper taking a code as a parameter fails `TestRegistryMatchesCallSites`; use a per-sentinel `switch` with literal codes like `buttonErr` does.

---

### `internal/supervisor/history.go` (service)

**Analog:** itself (28 lines). Extend with the broker's fault data:
```go
seq, samples := s.broker.History(time.Duration(r.WindowS * float64(time.Second)))
res := control.HistoryResult{Seq: seq, WindowS: r.WindowS, Samples: samples}
if n := len(samples); n > 0 {
	res.T = samples[n-1].T
}
```
Change the broker call to return the fault events and active-at-start from the same critical section so `seq` stays consistent.

---

### `internal/apperr/codes.go` (registry)

**Analog:** itself, the ExitFailed block (lines 15-37 region):
```go
"unknown_fan":            ExitFailed,
"unknown_key":            ExitFailed,
"value_out_of_range":     ExitFailed,
```
Add `"unknown_fault": ExitFailed,` (sorted) in the same change as its first literal call site (Pitfall 9; the AST scan fails on an unused registered code).

---

### `internal/cli/cli.go` (controller, request-response)

**Analog:** `SetCmd` (lines 126-130) and `SetCmd.Run` (418-449).
```go
type SetCmd struct {
	Pairs    []string `arg:"" name:"key=value" help:"..."`
	Instance string   `name:"instance" short:"i" help:"Instance name (default: $SIL_INSTANCE, else the single live instance)."`
}
...
key, val, ok := strings.Cut(pair, "=")
if !ok || key == "" || val == "" { return apperr.Failed("invalid_argument", ..., map[string]any{"pair": pair}) }
if _, dup := values[key]; dup { ... }
raw, err := json.Marshal(val)          // values go as JSON strings exactly as typed
...
_, client, err := connect(c.Instance)
if err != nil { return err }
res, err := client.Set(env.context, control.SetRequest{Values: values})
if err != nil { return err }
env.result = res
```
Add `FaultCmd{Set, Clear, List}` wired in `CLI` (line 51). Grammar (probed in RESEARCH with kong v1.17.0): `Port *int` optional positional for clear, `Params []string arg optional name:"key=value"`. The "operations parity" test `internal/cli/operations_test.go` (`TestOperationsCLI`) picks up each row's `CLI:` string automatically, so the three example strings in the rows must parse. Add `fault` to the `WatchCmd.Kind` help text (line 147).

---

### Test fakes (edit): `internal/control/control_test.go` (`tableFake`, `logsControl`, `fansControl`), `internal/cli/cli_test.go` (`fakeControl`), `internal/web/guard_test.go` (`keyControl`, `recControl`; `reads` map at ~line 194), `uitest/bench_test.go` (`bench`)

**Analog:** each fake's existing `Set`/`Fans` method in the same file. Add the three new methods; `recControl` must count mutations in `fault.set`/`fault.clear` (not `faults`). Add `"faults": true` to the `reads` allow-list in `TestCSRFCoversEveryMutatingRoute` (Pitfall 10).

---

### `ui/web/js/api.js` (client)

**Analog:** itself, `OPS` (lines 1-9):
```js
export const OPS = {
  fans: ["GET", "/api/v1/fans"],
  set: ["POST", "/api/v1/set"],
  history: ["GET", "/api/v1/history"],
  "button.down": ["POST", "/api/v1/buttons/{id}/down"],
};
```
Add `faults`, `"fault.set"`, `"fault.clear"` with the exact method/path of the Operations rows (`ui/ui_test.go` `TestJSOpsInOperations` checks them). Calls use `call(name, { body })`.

---

### `ui/web/js/store.js` (store, event-driven)

**Analog:** itself, the `apply` switch (lines 18-95). Snapshot replaces state with a `structuredClone` (lines 24-30); per-kind cases fold into `ports[i]`. Add `case "fault":` (set: upsert `{kind, params}` into `ports[i].faults`; update: replace params; clear: remove). The page derives no group logic; a replace arrives as clear + set (UI-SPEC).

---

### `ui/web/js/app.js` (controller)

**Analog:** itself.
- `const KINDS = "duty,rpm,tach,state,fan,load,button,env,leds,firmware,sim,sample";` (line 15): append `fault` or the page never sees a fault event (Pitfall 11).
- History join (lines 33-126): `join.held` holds `sample` frames until `GET /api/v1/history` answers (`finishJoin` line 86 calls `loadHistory(res)` then replays frames with `seq > res.seq`; `failJoin` at ~111). Hold `fault` frames the same way; `loadHistory` replaces marks as it replaces rings; `failJoin` clears marks; `HELD_MAX` counts both.

---

### `ui/web/js/plot.js` (component, streaming)

**Analog:** itself. Hooks (lines 197-215): `drawAxes` already holds the centre-line function; add the band/lane function to that array (under traces) and a new `hooks.draw` array (flags, over traces).
```js
hooks: {
  drawAxes: [
    (u) => {
      const { left, top, width, height } = u.bbox;
      const ctx = u.ctx;
      const lw = Math.max(1, Math.round(globalThis.devicePixelRatio || 1));
      ctx.save();
      ...
      ctx.restore();
```
Colour: `FALLBACK_COLOR` (line 24) and `channelColor(panel)` (line 78-80) read a CSS token at draw time; do the same for `--fault`. Marks live in module scope beside `rings`, never in store or reactive state; mark a port dirty on a fault event so the existing 20 Hz rAF `setData` repaints. x values are sim seconds (`t / 1e6`, as in `ring.js`).

---

### `ui/web/js/faults.js` (new: key bank + parameter menu)

**Analog:** `ui/web/js/inputs.js` (`initFanSelects(root)` line 43, `changeFan(select)` line 50, `fillOptions` line 74, `portIndex` line 37). Copy: per-panel init over the `#ports` template instances, build from `GET /api/v1/fans`-style catalog fetch (use `faults` the same way), pending/error handling of `changeFan` (disabled while in flight, `.error` class for 5 s, server message verbatim via the message module `message.js`), `input.dirty` handling from the environment inputs. Use `textContent` for catalog strings (security note). Lit state only from `store` `ports[i].faults`.

---

### `ui/web/index.html` and `ui/web/app.css`

**Analog:** `<template id="port-panel">` (index.html:53-): insert `div.bankwrap[data-ui-only]` between the first `.row` (fan select) and `.row.loads`; add a fourth legend `.key` entry `FAULT` in `.legend`. CSS: copy `select.error, input.error` outline rule (app.css:339-343) for `.fkey.error`, `input.dirty` (330) for menu inputs, and the `button { min-width: 72px; padding: 0 16px }` override pattern (334-337) for `.fkey { min-width: 52px; padding: 0 4px }`. Add `--fault`, `--fault-face` to `:root` (app.css:7). Also change the single 16 px rule to 14 px per UI-SPEC. No inline styles (CSP `style-src 'self'`).

---

### `e2e/faults_test.go` (new, build tag `sil_e2e`)

**Analog:** `e2e/restart_test.go` (header lines 1-40: `//go:build sil_e2e`, `newEnv(t)`, `env.Up(t, name)`, helper struct holding port/key). Add a `sil` CLI based flow via the existing `Env` helpers from `e2e/harness_test.go`; assert the firmware-visible effect through `portN.rpm`/status and FAULT-09 lifecycle (fw restart keeps, sim restart clears with history interval closed).

### `uitest/faults_test.go` (new, build tag `sil_ui`)

**Analog:** `uitest/inputs_test.go` (header lines 1-40: tag, imports of `cdptest`, `control`, `events`, `web`, `ui`; JS-evaluating helpers returning JSON structs, e.g. `fanSelects`). Drive the page through the `bench` fake; assert a key is lit iff its kind is in `ports[i].faults`, marks equal before and after reload, and extend `uitest/parity_test.go` events table with `fault`. `uitest/layout_test.go` moves to the 1278x1308 and 2560x1305 baselines via per-test CDP device metrics (Pitfall 14).

## Shared Patterns

### Table is identity
**Source:** `internal/control/operations.go:39-72` (`Operations` + `init()` panic checks)
**Apply to:** `model.FaultKinds`; validation, catalog reply, CLI help and the page key bank all read it. No per-kind `if` ladders outside the model.

### Literal apperr codes at call sites
**Source:** `internal/supervisor/supervisor.go:928-942` (`buttonErr`), `internal/apperr/codes.go`
**Apply to:** every fault error. `apperr.Failed("<literal>", msg, detail)`; `TestRegistryMatchesCallSites` rejects non-literal codes and unused registered codes.

### Request-body handling
**Source:** `internal/control/operations.go:255-276` (`opSet`)
**Apply to:** `opFaultSet`, `opFaultClear`.

### Parse outside the lock, apply inside `applyChange`
**Source:** `internal/supervisor/supervisor.go:1198-1261`
**Apply to:** `SetFault`, `ClearFault`, and `Set` itself after extraction.

### Events before publish, publish before reply
**Source:** `internal/engine/engine.go:876-877`
**Apply to:** every fault change in `handleApply`.

### Stateless keyed hash, one stream per purpose
**Source:** `internal/model/noise.go:19-41`
**Apply to:** `intermittent` pulse loss (new domain constant; never alter `z`).

### Page is a pure client
**Source:** `ui/web/js/inputs.js` (`changeFan`) and `ui/web/js/store.js`
**Apply to:** `faults.js`, `plot.js` marks: state only from server snapshot/events/history, no optimistic UI, server errors shown verbatim, no validation in JS.

## No Analog Found

| File / Piece | Role | Data Flow | Reason |
|--------------|------|-----------|--------|
| Fault ring + base fold in `events.Broker` | service | pub-sub | The existing ring stores samples only; bounded-ring eviction folded into a base map is new (use RESEARCH sketch, modelled on the sample `record`). |
| Canvas band/lane/flag drawing in `plot.js` | component | streaming | Only the centre-line `drawAxes` hook exists; use RESEARCH Pattern 6 and UI-SPEC geometry. |
| Parameter side menu (`div.fmenu`) | component | request-response | No popover/menu exists on the page; compose from `inputs.js` input handling and UI-SPEC. |
| `Engine.Do` returning a per-op result | service | request-response | `Apply` only returns an error; `applyOp.reply` is `chan struct{}` today. Extend it as RESEARCH Pattern 3 says. |

## Metadata

**Analog search scope:** `internal/{model,engine,events,control,supervisor,cli,apperr}`, `ui/web`, `uitest`, `e2e`
**Files scanned:** about 25 read in full or by range; tracked-file list checked via `git ls-files` (no gitignored mirrors named)
**Pattern extraction date:** 2026-11-12
