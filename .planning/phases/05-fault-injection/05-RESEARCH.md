# Phase 5: Fault Injection - Research

**Researched:** 2026-11-12
**Domain:** Go simulator internals (model overlay, engine actor, supervisor concurrency, control API table, CLI, vanilla-JS page with uPlot). No new packages, no C++ or protocol change.
**Confidence:** HIGH (everything below was read from the code in this session; design choices that the code cannot decide are listed in the Assumptions Log)

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

Fault kinds (names used below; exact spelling at Claude's discretion): `stuck`, `no_start`, `frozen`, `late_start`, `degraded` (group MECH); `tach_dead`, `wrong_ppr`, `intermittent` (group TACH); `unplugged` (group PLUG). The kinds, their group, their params (default/min/max) and their description live in one `model.FaultKinds` table. That table is the identity of a fault, the way `control.Operations` is the identity of the API: validation, the catalog reply, CLI help and the page's key bank all read it.

- **D-01:** Several faults can be active on one port at once, **one per conflict group**: MECH, TACH and PLUG. A mechanical and a tach fault combine (degraded + intermittent = a worn fan with a flaky connector). The model applies active faults in a fixed precedence (unplugged → mechanical → normal dynamics; tach faults act only on the tach path). Reversibility: costly.
- **D-02:** Setting a fault that conflicts with an active one in the same group **replaces it**. Watch shows a clear event for the old fault and a set event for the new one, and the reply lists the replacement. One call, no clear-first step.
- **D-03:** Setting an already active kind with new params **updates the params in place**: one `fault` event carrying the new params. The active interval continues, so the scope shows no new band, only an update marker (D-17).
- **D-04:** Clear works **per kind** (`sil fault clear 1 stuck`), **per port** (`sil fault clear 1`) or **across all ports** (`sil fault clear` with no port, a teardown convenience). Clearing a kind that is not active is a **no-op that succeeds**, emits no event, and says in the reply that nothing changed. Clear is idempotent for test teardown.
- **D-05:** While a port is unplugged, its other faults **stay recorded and apply again after replug**. A fan swap via `set portN.fan=ID` still clears every fault on that port with events (FAULT-09).
- **D-06:** `stuck` on a running fan: shaft rpm goes to **0 in one step**. The firmware sees it in its next 1 s window. The fan stays at 0 at any duty.
- **D-07:** `frozen`: shaft rpm is **held at its value at set time**, duty ignored. The **tach path keeps running normally** on the held speed (pulse quantisation and seeded noise).
- **D-08:** `degraded` and `late_start` are parameterised as **factors and offsets on the fan's own values**. Example shapes: `degraded{max_rpm=0.7, tau=2.0}` scales the curve RPMs and multiplies the taus; `late_start{start_duty=+0.15, delay_s=+3}` adds to the fan's start duty and start delay. Every param has a default, min and max in FaultKinds; an omitted param takes its default. Reversibility: costly.
- **D-09:** `intermittent{loss}` drops **each pulse with probability `loss`**, decided by the existing stateless keyed hash (seed, port, pulse/sim-time). Needs its own hash domain/stream so enabling it never shifts the tach-noise values.
- **D-10:** `no_start` and `late_start` set on a **running** fan: the fan **keeps running**; the fault takes effect from the next standstill. The catalog description states this.
- **D-11:** Airflow and power **follow the shaft rpm** via the fan laws under every mechanical fault. **`stuck` shows locked-rotor power**: `power_w` at the datasheet max, airflow 0. `unplugged` is airflow 0 and power 0. Tach faults leave airflow and power unchanged. Null stays null for fans without datasheet values (04 D-16).
- **D-12:** On clear, a mechanical fault **resumes from the current shaft state**: stuck (at 0) → normal start logic from rest; frozen → normal dynamics from the held rpm toward the duty's target; degraded → relaxes to the healthy curve with the normal taus. Clearing `unplugged` starts from rest at the current duty.
- `tach_dead` reports 0 rpm while the shaft spins. `wrong_ppr{ppr}` overrides the fan's ppr on the tach path, so the firmware's reading scales by ppr/2.
- **D-13:** Params are trailing **key=value pairs**: `sil fault set 1 degraded max_rpm=0.7 tau=2`, matching `sil set`. Unknown param → existing `unknown_key`, out-of-range → `value_out_of_range`. Unknown kind gets a registered code (prefer reuse; a new `unknown_fault` only if nothing fits); bad port uses the existing code path. Keep new apperr codes minimal.
- **D-14:** **`sil fault list`** (one `faults` row, `GET /api/v1/faults`, LAN) returns the **FaultKinds catalog** (kind, group, description, params with default/min/max) **plus the active faults per port**. Active faults also appear in `sil status` (`ports[n].faults`, additive, status schema stays 1).
- **D-15:** **One port per call** for `set`. Each call is one shared `applyChange` (extracted from supervisor `Set`, keeping the 03.1 concurrency fixes). `clear` with no port is the only multi-port operation.
- **D-16:** A successful `set`/`clear` prints, read after Apply, **the port's resulting fault list plus what changed**: `{port, faults:[{kind, params}], changed:[{kind, action: set|update|clear|replaced}]}`. Clear-all returns the same per port. Shape at Claude's discretion beyond these fields.
- **D-16a:** The `faults`, `fault.set`, `fault.clear` rows are **LAN: true**, like `set` and `press`, behind the existing Host allowlist and CSRF guard. Covered by `TestCSRFCoversEveryMutatingRoute` and `TestOperationsCLI` without new guard code.
- **D-17:** Scope-style front panel per port panel: backlit keys, one per kind, in bezel sections MECH / TACH / PLUG under the fan select. **Lit state comes only from `ports[i].faults` in the server snapshot.** Unlit key press sets with default params; lit key press opens a side menu (number inputs pre-filled with current params, bounded by catalog min/max, Apply and Clear). The server validates; the page only sends.
- **D-18:** Each port's scope marks fault intervals as **translucent shaded bands, one lane per conflict group**, from set to clear and open-ended while active, with **inverted triangle flags** on the top graticule edge at each set, clear and param update. Drawn in a uPlot draw hook, styled through CSS tokens (CSP `style-src 'self'`).
- **D-19:** **Marks survive a page reload.** `sil history` / `GET /api/v1/history` also return the `fault` events inside their window **plus the faults active at the window start**.

Carried forward: lifecycle FAULT-09 (kept across `sil fw restart`; cleared by `sil sim restart` and `sil down`; cleared with a `fault` event on a fan swap; this supersedes `.planning/research/ARCHITECTURE.md` §3). Faults are a model-level overlay (`model.Faults` inside `Plant.Step`/`Frame`), never engine-side output hacks; loaded fan params are never edited. Fault changes travel through the engine's single inbox `Change` (new `Faults` field), emitting the `fault` event before `publish()` and the reply. Shaft `rpm` stays truth; `tach_rpm` is what the firmware sees. A stuck or unplugged fan is `state: stopped`. Sim-bus protocol 1; `protocol/PROTOCOL.md`, bus vectors and `components/sim_bus` stay untouched. Noise from the stateless keyed hash; no `math/rand` (lint).

### Claude's Discretion

- Exact kind and param names, defaults and ranges (within D-08/D-09), e.g. `wrong_ppr` default 4, range 1-16.
- Precise reply JSON shape beyond D-16, and the event `Params` field shape.
- Key abbreviations, the fault colour token(s), pending-key feedback while a request is in flight, and side-menu layout.
- Whether `unplugged` shows any extra indicator on the port card beyond its lit key.
- Choice between reusing `invalid_argument` and adding `unknown_fault` for an unknown kind.

### Deferred Ideas (OUT OF SCOPE)

- PWM-line-open fault (fan runs at 100 % because of the internal pull-up): Intel behaviour unverified; revisit with Phase 7/8 hardware.
- Time-varying faults (wear ramp over sim time), scheduled faults and fault profile files: v0.4 stimulus work.
- Multi-port `set` (`1,3` / `all`): not needed now; scripts loop (D-15).
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| FAULT-02 | stuck/blocked (RPM 0 at any duty) or frozen at current RPM | `Plant.advance` overlay (Pattern 1); stuck = rest state every step, frozen = hold state + synthetic integral; Pitfalls 1, 2 |
| FAULT-03 | late start (raised start duty, longer start delay) or no start from standstill | effective `Params` copy (StartDuty/StartDelay edits) computed on `SetFaults`; `no_start` = StartDuty above any clampable duty; Pitfall 4 |
| FAULT-04 | tach faults: dead tach, wrong ppr (ppr/2), intermittent pulse loss | tach path only: `stepTach` pulse count + ideal-tach scale helper; new hash domain in `noise.go`; Pitfalls 3, 6 |
| FAULT-05 | unplug and replug at runtime | `unplugged` PLUG fault resets state to rest each step, `Outputs()` returns 0/0; replug = clear; Pitfall 2 |
| FAULT-06 | degraded fan with parameters | effective `Params` copy: scaled curve and flat RPMs, multiplied taus; Pitfall 5 |
| FAULT-07 | `sil fault set/clear/list` + JSON API rows; registered error codes | three `control.Operations` rows, kong `FaultCmd`, `apperr` mapping with literal codes (Pattern 5, Pitfall 9) |
| FAULT-08 | active faults in `sil status`, `fault` event in `sil watch` | `PortStatus.Faults`, `events.Kinds` + `fault` event with `Action`/`Params`/`Reason`; Pitfall 8 |
| FAULT-09 | lifecycle: kept over fw restart, cleared by sim restart / down, cleared with event on fan swap | faults live only in the engine (Pattern 3); `stopped()` emits clears; `handleApply` fan swap emits clears |
| FAULT-10 | web page switches faults through the same API | `api.js` OPS rows, catalog-built key bank, `KINDS` string must include `fault` (Pitfall 11) |
| FAULT-11 | scopes mark when a fault was active | history gains fault events + active-at-window-start (Pattern 4); `plot.js` `drawAxes`/`draw` hooks (Pattern 6) |
</phase_requirements>

## Project Constraints (from CLAUDE.md)

From `/home/claude/esphome-sil/.claude/CLAUDE.md` (and the home-level CLAUDE.md):

- Simulator, CLI and web server are **Go**, single static binary, embedded UI; no Python in the simulator. [VERIFIED: .claude/CLAUDE.md "Constraints"]
- Web UI: **no build step, no external CDN at runtime**, vendored plot library (uPlot). The shipped page is vanilla ES modules, not Alpine (UI-SPEC amendment 03-09). [VERIFIED: 05-UI-SPEC.md "Stack note"]
- Tests are stdlib `testing` (no testify). stdout of the CLI is reserved for one JSON value; slog goes to stderr. [VERIFIED: .claude/CLAUDE.md Supporting Libraries table]
- Chip-agnostic sim layer; sim-bus protocol, web UI, `fan.toml` schema and Lua API are internal while 0.x.
- Dev tools: `go vet`, `gofmt` (via `make check`).
- GSD workflow enforcement: file edits go through a GSD command (this research writes only the phase RESEARCH.md).
- `internal/model` bans `math/rand` (lint, `checkGlobalRand`); only `internal/clock` may read wall time (`TestNoWallClock`).

## Summary

Phase 5 is a pure Go + vanilla-JS phase on top of existing seams; no new library is needed and nothing changes on the C++ or protocol side. Every fault is expressible as the value the Go side puts on `portN.rpm`, so the work is: (1) a `model.Faults` overlay inside `Plant` that wraps the three `advance(...)` call sites and the tach accumulator, (2) an engine `Change.Faults` path that mutates the plant, emits `fault` events, and clears faults on fan swap and on engine stop, (3) a supervisor `applyChange` extracted from `Set` so that `Set` and the new fault operations share one lock/record/Apply/ErrStopped/rollback body, (4) three new `control.Operations` rows plus a `fault` CLI group, (5) `fault` events in the broker with a bounded fault ring that gives `history` its fault events and "active at window start", and (6) the page: a catalog-built key bank, a `fault` fold in `store.js`, and uPlot `drawAxes`/`draw` hooks for bands, lanes and flags.

The concurrency risk is the extraction, not the faults. Faults live **only in the engine** (the FAULT-09 lifecycle makes a supervisor-side record pointless: a `sil fw restart` never touches the engine, and a `sil sim restart` must drop them), so the shared `applyChange` needs no new recorded state. What it must keep intact from Phase 3.1 are the four behaviours pinned by `TestSetRollbackDoesNotRaceSet`, `TestSetInTheShutdownWindowIsStopping`, `TestSetCancelledByShutdownRollsBack` and `TestSetAndSimRestartKeepRecordAndEngineEqual`: the `inMu` critical section, `Apply` on `withDown(context.WithoutCancel(ctx))`, the `engGap`-based decision on `ErrStopped`, element-wise rollback (`copy(s.fans, prevFans)`), and `stopping || isDown(s.downReq)` answering `stopping`. A fault operation differs from `Set` in exactly one arm: an `ErrStopped` in a restart gap must **not** "stand" (there is no record to seed the next engine with, and sim restart clears faults), so it is refused.

**Primary recommendation:** Put fault semantics in `internal/model` as a pure `Faults` value + `FaultKinds` table applied through one `Plant.advance` wrapper (effective-`Params` copy for degraded/late/no-start, state overrides for stuck/frozen/unplugged, tach-path hooks for the three tach faults); keep the active set in the engine only; extract `applyChange(ctx, change, mode)` from `Set` without touching its arms; make history carry fault events from a bounded broker fault ring that folds evicted events into a base state.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Fault semantics (what each kind does to shaft/tach/airflow) | `internal/model` (pure) | — | Pure function of (Params, State, Faults); unit-testable without sockets, reusable by Phase 6 replay |
| Active fault set, set/clear/replace rules, events | `internal/engine` (single-writer actor) | — | One inbox event per change keeps "status after Apply shows the change"; lifecycle (swap, stop) is an engine event |
| Validation of kind/port/params, error codes | `internal/supervisor` (parse) over `model.FaultKinds` | `internal/control` (request types, row table) | Same split as `parseSet`: pure parse outside `inMu`, apply inside |
| Concurrency (restart gap, shutdown, rollback) | `internal/supervisor` `applyChange` | — | Phase 3.1 fixes live here |
| API surface (rows, LAN policy, CSRF) | `internal/control` `Operations` | `internal/web` (guard, unchanged) | Table is identity; guard code needs no change |
| CLI grammar | `internal/cli` (kong `FaultCmd`) | — | Pure client of `control.Client` |
| Event history (fault events + active at start) | `internal/events` broker | `internal/supervisor/history.go` | Broker already owns the sample ring and seq consistency |
| Key bank, parameter menu, lit state | Browser (`ui/web/js`) | API | Pure client: renders `ports[i].faults` and the catalog |
| Scope bands/flags | Browser `plot.js` (uPlot hooks) | History API | Canvas drawing from module-scope mark state |

## Standard Stack

### Core

No new dependencies. Everything is stdlib plus what `go.mod` already holds. [VERIFIED: .claude/CLAUDE.md Supporting Libraries; `go.mod` contains `github.com/alecthomas/kong v1.17.0`, confirmed by `grep kong go.mod` this session]

| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| Go | 1.27.3 | all server code | installed: `go version go1.27.3 linux/amd64` [VERIFIED: bash this session] |
| `github.com/alecthomas/kong` | v1.17.0 | `sil fault set/clear/list` grammar | existing CLI framework |
| uPlot | 1.6.32 (vendored) | scope draw hooks | existing; hook order verified in the vendored file |
| stdlib `testing`, `net/http` `ServeMux`, `encoding/json`, `math`, `math/bits` | Go 1.27 | tests, rows, JSON, hash | project rule: no testify, no router lib |

### Supporting / Alternatives Considered

| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| Faults recorded in `supervisor.fans` (ARCHITECTURE.md §3 sketch) | engine-only | The sketch had faults surviving a sim restart; FAULT-09 reverses that, so a supervisor record would have to be cleared on every restart and would add a second source of truth. Engine-only is simpler and is what FAULT-09 means. Resolved: engine-only (Open Question 1, CONTEXT D-20). |
| Path-parameter rows (`POST /api/v1/ports/{port}/faults/{kind}`) | body-parameter rows (`POST /api/v1/faults/set`, `POST /api/v1/faults/clear`) | The CSRF test substitutes only `{id}` in `op.Path`; body rows need no test change and match `set`. Recommended: body rows. |
| Per-pulse stateful RNG for `intermittent` | stateless hash of (seed, port, pulse ordinal) | Stateless is the rule (MODEL-10, no `math/rand`) and is tick-timing independent |

**Installation:** none. **Version verification:** not applicable (no new package). Go and Chrome are present (Environment Availability).

## Package Legitimacy Audit

No external packages are installed or added by this phase. `go.mod`/`go.sum` stay unchanged, so no `package-legitimacy check` run is needed.

**Packages removed due to [SLOP] verdict:** none
**Packages flagged as suspicious [SUS]:** none

## Architecture Patterns

### System Architecture Diagram

```
 sil fault set 1 degraded tau=3 ─┐                      page key press ─┐
 (kong FaultCmd, JSON strings)   │                      (api.js call)  │
                                 ▼                                     ▼
                      control.Client / LAN handler ── control.Operations rows
                      faults | fault.set | fault.clear   (Host allowlist + CSRF guard unchanged)
                                 │
                                 ▼
          supervisor.SetFault / ClearFault / Faults
            parse: kind, port range, params  ──►  model.FaultKinds (table = identity)
                                 │   (outside inMu; apperr codes literal at call sites)
                                 ▼
          supervisor.applyChange(ctx, change, mode)      ◄── Set shares this body
            isStopping? ctx.Err? ─► inMu ─► [record, fault ops: none] ─► Apply on
            withDown(WithoutCancel(ctx)) ─► ErrStopped: gap? / shutdown? / dead? ─► rollback
                                 │
                                 ▼
          engine inbox: evApply{Change{Faults:[]FaultOp}}   (single writer)
            handleApply:  fans first (swap ⇒ clear events, reason fan_swap, NewPlant)
                          then faults (replace/update/set/clear ⇒ fault events)
                          emitState + emitLoad(false) ─► publish() ─► reply(result)
                                 │
              ┌──────────────────┼──────────────────────────┐
              ▼                  ▼                          ▼
        model.Plant         events.Broker              Snapshot.Ports[i].Faults
        SetFaults/advance   Publish(fault)             ─► Status.ports[i].faults
        (stuck/frozen/…)    fault ring + base fold     ─► WS snapshot (parity test)
              │                  │
              ▼                  ▼
        Frame()/Reading()   History(window) = samples + fault events + active-at-start
        ─► portN.rpm bus         │
        frames (protocol 1)      ▼
                           page: store.js folds `fault` frames; plot.js marks
                           (module-scope intervals/flags; drawAxes bands+lanes, draw flags)

 engine stopped() (sim restart / down / failure): emit clear (reason engine_stopped) per active fault
 sil fw restart: engine untouched ⇒ faults kept
```

### Recommended Project Structure

```
internal/model/
├── faults.go          # FaultKinds table, Fault/Faults types, Validate/New, effective-params builder
├── faults_test.go     # per-kind behaviour, stacking, tick-independence, determinism
├── plant.go           # advance wrapper, SetFaults, tach hooks (edit)
├── noise.go           # + dropU(seed, port, ordinal) with its own domain constant (edit)
├── derive.go          # Outputs(): locked-rotor / unplugged branches (edit)
└── tach.go            # Tach gains pulse ordinal counter (edit)
internal/engine/engine.go   # Change.Faults, ApplyResult, handleApply fault branch, stopped() clears, PortState.Faults
internal/events/events.go   # "fault" in Kinds, Event.Action/Params, fault ring + base fold, History extension
internal/control/
├── operations.go      # 3 rows + 3 handlers
├── control.go         # Control interface (+3 methods), request/result types, PortStatus.Faults, HistoryResult fields, Client methods
internal/supervisor/
├── supervisor.go      # applyChange extraction; Set rewritten on top of it
├── faults.go          # SetFault / ClearFault / Faults + parse
└── history.go         # extended
internal/cli/cli.go    # FaultCmd{Set, Clear, List}
internal/apperr/codes.go    # + unknown_fault (recommended)
ui/web/js/{api,store,app,view,plot}.js, ui/web/js/faults.js (new: bank + menu), ui/web/{index.html,app.css}
e2e/faults_test.go, uitest/faults_test.go (new)
```

### Pattern 1: One `advance` wrapper inside `Plant` (overlay, never edit loaded params)

**What:** `plant.go` calls the package function `advance(pl.params, state, duty, dt)` in exactly three places: `stepIdeal` (twice, the second for the partial gate-edge area) and `stepTach`. [VERIFIED: internal/model/plant.go:65, 72, 91; `grep -n "advance("` output: `plant.go:65: next, in := advance(pl.params, start, duty, dt)`, `plant.go:72: _, part := advance(pl.params, start, duty, g.gateEnd-t0)`, `plant.go:91: next, in := advance(pl.params, pl.state, duty, piece)`]. Replace all three by `pl.advance(state, duty, dt)` that is a pure function of `(pl.params, pl.eff, pl.faults, state, duty, dt)`:

- `unplugged` or `stuck` → return the rest state and `Integral{}` (no area, no moving seconds). Force `Running=false` even for a `BelowMin == "hold"` fan (see Pitfall 2).
- `frozen` → return `s` unchanged with `Integral{Area: s.RPM*sec, MovingS: sec if s.RPM>0}`.
- otherwise → `advance(pl.eff, s, duty, dt)` where `pl.eff` is the **effective Params** computed once in `SetFaults` (a `Clone()` with the degraded/late/no-start edits). `pl.params` is never touched, so a clear restores the exact previous behaviour [CONTEXT carried-forward decision].

Because the wrapper is a pure function of its arguments, the gate-edge partial advance in `stepIdeal` (which re-runs `advance` on the step's start state) stays correct under every fault.

**Effective-params edits** (all on the clone):
- `degraded{max_rpm=f, tau=m}`: every `Curve.Up`/`Curve.Down` point `RPM *= f`; `MaxRPM *= f`, `MinRPM *= f` (keeps the legacy synthesised curve and anything reading flat fields consistent); `TauUp *= m`, `TauDown *= m`. Scaling preserves "rpm non-decreasing" so `Curve.At` stays valid. Freeze the coast: if `CoastTau == 0` set `eff.CoastTau = base.TauDown` so a legacy fan's unpowered coast (which falls back to `TauDown`, see Pitfall 5) does not slow down with the drive taus.
- `late_start{start_duty=+a, delay_s=+d}`: `StartDuty = min(StartDuty+a, 1)`, `StartDelay += d`. Clamp at 1 so "late" never silently becomes "no start".
- `no_start`: `StartDuty = 2` (duty is clamped to 0..1 inside `advance`, so `duty >= StartDuty` can never hold). Running fans are unaffected (D-10) because the start branch is only evaluated for `!running`. [VERIFIED: internal/model/fan.go `advance`: `case running: ... case duty >= p.StartDuty:`]
- `no_start` and `late_start` are in one group (MECH) so they never stack with each other.

**Stuck/unplugged transitions:** `Plant.SetFaults(next)` must apply the instantaneous part synchronously, because `handleApply` publishes before replying and the contract is that a status read after Apply shows the change: entering `stuck`/`unplugged` sets `state = rest` (RPM 0, Running false, StartElapsed 0); **leaving** `stuck`/`unplugged` sets `state = Initial(pl.params)` (restores `Running=true` for "hold" fans, D-12 "start from rest at the current duty"). Entering `frozen` keeps the state (held at set time, D-07); leaving it keeps the state (D-12).

### Pattern 2: Tach-path faults act only in `stepTach` / the ideal scale helper

`stepTach` computes `g.phase += max(area,0)/60*ppr`, then `n := floor(phase+pulseEps)` and counts `n` pulses into `g.pulses` and `g.gatePulses`. [VERIFIED: internal/model/plant.go `stepTach`: `g.phase += max(area, 0) / 60 * ppr` / `n := math.Floor(g.phase + pulseEps)`]. Hooks:

- `wrong_ppr{ppr}`: use `ppr` from the fault instead of `float64(pl.params.Tach.PPR)`. Board ppr stays `BoardPPR`; the reading scales by `ppr/BoardPPR` exactly as required. [VERIFIED: internal/model/tach.go: `BoardPPR = 2`]
- `tach_dead`: still run the phase accumulator (so clearing resumes cleanly) but add 0 to `pulses`/`gatePulses`.
- `intermittent{loss}`: for each of the `n` whole pulses, increment a **pulse ordinal** on `Tach` (new field, always incremented, whether or not the fault is active) and drop the pulse when `unit(dropHash(seed, port, ordinal)) < loss`. The hash is a new function in `noise.go` with its own domain constant mixed into the key, so `z(seed, port, bucket)` values never move (D-09 "one stream per purpose"). Ordinal-keyed (not sim-time keyed) makes the drop pattern independent of tick timing, the same property the bucket split gives the noise.
- **Ideal-tach fans** (`Params.Tach.PPR == 0`, every schema 1 fan) have no pulses. `Frame()`, `Current()` and the gate area of `stepIdeal` must apply one scale helper: `tach_dead` → 0, `wrong_ppr` → `ppr/BoardPPR`, `intermittent` → `1-loss` (expected value; a documented limit, ideal fans have no pulse train to thin; *superseded 2026-11-12 by the CONTEXT D-09 amendment: a seeded per-gate jitter factor with mean 1-loss, see plan 05-02*). Scale `in.Area` and `part.Area` where they enter `g.gateArea` (not the shaft state) so the reading is time-weighted when a fault is set mid-gate. With no tach fault active the scale is exactly 1 and the schema 1 bit-identity guarantee in the `Plant` doc comment is preserved: **skip the multiply when the scale is 1**, do not multiply by 1.0 (that is bit-identical anyway, but the explicit branch keeps the property obviously true).

### Pattern 3: Faults live in the plant; the engine is the only writer; events at the engine

- Storage: `portRuntime.plant` holds the `Faults`; `PortState` gains `Faults []model.Fault` (deep-copied per snapshot, see Pitfall 7). `NewPlant` starts healthy, so **a fan swap clears faults for free**; the engine only has to *emit* the clears. In `handleApply` (current order: env, then `Fans` loop with `NewPlant` and `fan`, `state`, `tach`, `load` events [VERIFIED: internal/engine/engine.go:841-880 region]) emit one `fault` clear event per active fault of that port with `Reason: "fan_swap"` **before** the `fan` event, then rebuild the plant.
- Stop: `stopped()` already releases held buttons with reason `engine_stopped` and publishes the final snapshot [VERIFIED: internal/engine/engine.go:661 doc comment: "A stopped engine holds nothing"]. Do the same for faults: emit `fault` clears with `Reason: "engine_stopped"`, drop them from each plant, then `publish()`. This covers `sil sim restart`, `sil down` and engine failure with one mechanism, and it is what makes history correct after a restart (an interval would otherwise stay open forever).
- Set path (inside `handleApply`, after fans, in one inbox event): for each `FaultOp`: group slot occupied by the same kind → params equal: no-op, no event; params differ: `update` event. Occupied by another kind → `clear` event for the old (`Reason: "replaced"`) then `set` event for the new. Empty → `set` event. Then `emitState(p)` and `emitLoad(p, false)` so `state` and the locked-rotor `load` change reach the stream immediately instead of on the 1 s `emitRPM` cadence; `publish()`; reply.
- Result: return the per-op result (`port`, resulting faults, `changed`) computed **inside** `handleApply` and carried back in the reply. Keep `Engine.Apply(ctx, Change) error` as a thin wrapper over a new `Engine.Do(ctx, Change) (ApplyResult, error)` so existing `Apply` callers (tests included) do not change. Reading a snapshot after `Apply` (what D-16 literally says) races with a concurrent `Set` and cannot know what changed; computing in the actor is exact.

### Pattern 4: History = samples + fault events + active-at-window-start

`Broker.History` returns `(seq, samples)` from a 3000-slot sample ring filled inside `Publish` under `mu`, the same critical section that assigns `seq`. [VERIFIED: internal/events/events.go: `HistoryCap = 3000`, `if ev.K == SampleKind { b.record(ev) }`]. Add, in the same critical section:

- `fault` appended to `Kinds` (so `sil watch` default and `kind=fault` work). `UnknownKind` and `WatchRequest.Validate` read `Kinds`, so nothing else changes. [VERIFIED: events.go:24 `var Kinds = []string{"duty", "rpm", "tach", "load", "state", "fan", "button", "env", "leds", "firmware", "sim"}`]
- *(Superseded 2026-11-12 by the CONTEXT D-19 amendment: fault events are retained by time, not in a 1024-event ring, and the cut is always the window start; see plan 05-09.)* A bounded fault ring (recommend 1024 events) plus a `base` map `(port,kind) → last set/update event` into which **evicted** events are folded, plus the largest t of any evicted event (the horizon). `History(window)` cuts the fault events at `faults_from` = max(t0, horizon + 1 µs), where t0 = newest sample t − window (no lower bound when there are no samples or window ≤ 0; the horizon term is absent while nothing was evicted). It returns the fault events with `t >= faults_from` and `active_at_start` = `base` folded forward with the ring events having `t < faults_from`. Fault events are published by one engine at a time on a clock that never goes back, so t never decreases with seq and every evicted event has `t < faults_from`. Both lists are therefore exact for the instant `faults_from`, however long a fault has been active, and memory stays bounded. `faults_from` equals t0 unless more than 1024 fault events were published after t0 (A9). A fault set 10 minutes ago and never changed still appears (it was folded into `base` when its set event fell off the ring), so the page draws its open band from the left edge.
- `HistoryResult` gains `Faults []events.Event`, `FaultsAtStart []events.Event` (never null, same rule as `Samples`; `opHistory` already normalises `Samples`) and `FaultsFrom int64` (`faults_from`, µs of sim time). `seq` stays consistent with all three because they are recorded under `mu`.

### Pattern 5: Operation rows, request types, error mapping

Add three rows (LAN true, body-parameter):

```go
// proposed rows (new code); fields follow the existing Operation struct
{Name: "faults", Method: "GET", Path: "/api/v1/faults", Transport: "json", CLI: "fault list", LAN: true, handler: opFaults},
{Name: "fault.set", Method: "POST", Path: "/api/v1/faults/set", Transport: "json", CLI: "fault set 1 stuck", LAN: true, handler: opFaultSet},
{Name: "fault.clear", Method: "POST", Path: "/api/v1/faults/clear", Transport: "json", CLI: "fault clear 1 stuck", LAN: true, handler: opFaultClear},
```

Existing rows for reference: [VERIFIED: internal/control/operations.go:51 `{Name: "set", Method: "POST", Path: "/api/v1/set", Transport: "json", CLI: "set temperature=22", LAN: true, handler: opSet},`]. The handlers copy `opSet`'s body handling (64 KiB `LimitReader`, `DisallowUnknownFields`, `invalid_argument` on a bad body).

- `fault.set` body `{"port":1,"kind":"degraded","params":{"max_rpm":0.7}}` with `Params map[string]json.RawMessage` so the CLI can send JSON strings exactly as typed (like `sil set`) and the page can send numbers; both go through the existing `parseNumber` (accepts a JSON number or a numeric string, rejects NaN/Inf/hex). [VERIFIED: internal/supervisor/supervisor.go `parseNumber` doc: "reads a JSON number or a JSON string holding a number; NaN and infinities are not numbers here"]
- `fault.clear` body `{"port":1,"kind":"stuck"}` where `port` and `kind` are optional (`*int`, `string`); `kind` without `port` is `invalid_argument`.
- Replies: one uniform shape for set and clear: `{"results":[{"port":1,"faults":[{"kind":"degraded","params":{...}}],"changed":[{"kind":"degraded","action":"set"}]}]}` (one entry for set and per-port clear, N for clear-all). One type avoids two reply shapes for one operation.
- Registered codes to reuse (all exit class 1): [VERIFIED: internal/apperr/codes.go:26 `"invalid_argument":       ExitFailed,`; :35 `"unknown_key":            ExitFailed,`; :36 `"value_out_of_range":     ExitFailed,`; :34 `"unknown_fan":            ExitFailed,`; :33 `"stopping":               ExitFailed,`; :45 `"engine_failed":          ExitInfra,`]. Mapping: bad port → `invalid_argument` with `{port, known:[1..n]}` (the button precedent: `checkButton` answers `invalid_argument` for an unknown id); unknown param → `unknown_key` with `{kind, key, known}`; non-number param → `invalid_argument`; out of range or non-integer where an integer is required → `value_out_of_range` with `{key,value,min,max}`; unknown kind → new `unknown_fault` (recommended, ExitFailed, precedent `unknown_fan`; alternative: `invalid_argument` with `known`); shutdown → `stopping`; dead engine → `engine_failed`.
- **Literal codes only at call sites.** `TestRegistryMatchesCallSites` scans `internal/` and `cmd/` and fails on an unregistered code, a code used with two classes, a non-literal code, or a registered code with no call site. [VERIFIED: internal/apperr/codes.go header comment]. A helper like `faultErr(code string, ...)` is a non-literal call site and fails the scan; map at the call site, the way `buttonErr` does.

### Pattern 6: Scope marks in uPlot

uPlot 1.6.32 fires `drawClear`, then axes/grid → `drawAxes`, then series → `drawSeries`, then `draw`. [VERIFIED: vendored ui/web/vendor/uPlot.iife.min.js: `...Ci("drawAxes")},series:function(){...` and `...Ci("drawClear"),Pl.forEach((l=>l())),Ci("draw")`]. `plot.js` already registers one `hooks.drawAxes` function (the centre lines). So **bands and lane strips go into the existing `drawAxes` array (under the traces), flags go into a new `hooks.draw` array (over the traces)**, exactly as UI-SPEC's layer column says. `u.valToPos(t, "x", true)` returns canvas pixels and `u.bbox` is in canvas pixels (the existing centre-line hook already multiplies by `devicePixelRatio` for the line width) [CITED: github.com/leeoniya/uplot demos via Context7 /leeoniya/uplot, `u.valToPos(val, 'x', true)` and `u.bbox` usage].

State: module-scope `marks: Map<port, {intervals: [], flags: []}>` beside `rings`, never in store state. A fault event marks the port dirty (`markDirty(port)`); the existing 20 Hz `requestAnimationFrame` loop already calls `setData`, which re-runs the hooks. The x scale is `[tmax-60, tmax]` where `tmax` is the newest sample's x, and x values are sim seconds (`t/1e6`) [VERIFIED: ui/web/js/ring.js `const x = t / 1e6;`], so marks use `t/1e6` too and open intervals end at `tmaxOf(ring)`.

### Anti-Patterns to Avoid

- **Engine-side output hacks** (zeroing the frame value, scaling `sendRPM`): not replayable, cannot express degraded/late start (ARCHITECTURE.md Anti-Pattern 1).
- **Editing `pl.params`** or the loaded fan: breaks "clear restores exact previous behaviour" and aliasing (`Params.Clone` exists for a reason).
- **Per-fault `if` ladders in the engine**: the table `FaultKinds` is the identity; validation, catalog, CLI help, page bank read it.
- **Recording faults in `supervisor.fans`**: a second source of truth that FAULT-09 immediately has to clear.
- **A page that lights a key from its own request** (D-17): lit state only from `ports[i].faults`.
- **Alpine or reactive wrappers around uPlot/mark state** (the project's standing pitfall).

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Param number parsing | a new parser | `parseNumber` in supervisor | already rejects NaN/Inf/hex/separators, accepts JSON number or numeric string; `sil set` and the page both depend on identical semantics |
| Fault drop randomness | `math/rand`, a stateful PRNG | `mix`/`unit` from `internal/model/noise.go` with a new domain key | lint bans `math/rand`; stateless keyed hash is tick-independent |
| Error codes | ad-hoc strings | `apperr.Failed("<literal>", ...)` + registry | AST scan enforces |
| Restart-gap / shutdown handling | a second copy of `Set`'s `ErrStopped` switch | one shared `applyChange` | divergence between copies is exactly how 03.1's F1/F2/F6 arose |
| Event fan-out and history seq consistency | a second broker or a separate mutex | extend `Broker.Publish`'s critical section | samples and fault events must be consistent with one `seq` |
| CLI flag/arg parsing | manual `os.Args` | kong struct tags (`*int` optional positional works, see below) | project standard |
| Locked-rotor/unplug special cases in the page | page-side derivation | server fields (`ports[i].faults`, `load` events) | the page derives nothing |

**Key insight:** every piece of this phase is an extension of an existing "table is identity / one inbox event / publish before reply / zero value is legacy" pattern. The only genuinely new algorithmic code is the effective-params builder, the tach hooks, the fault-ring fold, and the canvas drawing.

## Common Pitfalls

### Pitfall 1: Breaking the schema 1 / ideal-tach bit-identity
**What goes wrong:** `Plant`'s doc comment promises that for a fan without `[tach]` "the shaft, Running, Frame and Current of every schema 1 fan are bit-identical to v0.1.0". The wrapper or the scale helper changes arithmetic order even with no fault.
**Why:** multiplying every area by a scale, or routing the no-fault path through a clone.
**Avoid:** `SetFaults` with an all-healthy value stores `eff = params` (same value, no clone) and the wrapper's first branch is "no mechanical fault → `advance(pl.params, ...)` unchanged". Skip tach scaling when the scale is 1. Keep `fan_v010_test.go` and `s7_test.go` green untouched.
**Warning signs:** any diff in `fan_v010_test.go`/`startstop_test.go` expectations.

### Pitfall 2: "hold" fans (`BelowMin == "hold"`) and `state`
**What goes wrong:** `Initial(p)` returns `Running: p.BelowMin == "hold"` [VERIFIED: internal/model/fan.go `func Initial(p Params) State { return State{Running: p.BelowMin == "hold"} }`]. Using `Initial` as the stuck/unplugged state makes a "hold" fan report `state: running` at 0 rpm, contradicting "a stuck or unplugged fan is `state: stopped`".
**Avoid:** force `Running=false` while stuck/unplugged; restore `Initial(params)` on leaving them (Pattern 1). Add a unit test with a `hold` fan.

### Pitfall 3: Every tach read point must see the fault
`Frame()`, `Current()` (hello in-snapshot after `sil fw restart`), `Reading()`/gate bookkeeping and the `sample`/`tach` events all derive from the tach accumulator. A fault applied only at `Frame()` leaves `tach_rpm` in status and the page showing the healthy value. Apply the fault where pulses/area enter the accumulator so all readers agree, and assert it in a test that compares `Frame()`-driven mean, `Reading()` and `Current()` under each tach fault.

### Pitfall 4: `no_start`/`late_start` and `StartDuty` clamping
`advance` clamps duty to 0..1 before comparing `duty >= p.StartDuty`. [VERIFIED: internal/model/fan.go `case duty > 1: duty = 1`]. `no_start` must therefore use a `StartDuty` above 1; `late_start` must clamp at 1 so a large offset on a high-start fan does not become `no_start` silently. Also `StartDuty < MinDuty` is rejected at load time (01-05), but the effective params are built after load, so clamp rather than validate.

### Pitfall 5: degraded vs coast tau
A legacy fan has `CoastTau == 0`, meaning the unpowered coast uses `TauDown` [VERIFIED: internal/model/fan.go `segment`: `case !running && p.CoastTau > 0: tau = p.CoastTau`, else `tau := p.TauDown`]. Multiplying `TauDown` by the degraded factor would slow the coast too. Freeze `CoastTau` to the healthy `TauDown` when it is 0.

### Pitfall 6: `intermittent` determinism
The drop decision must not depend on tick pattern or on how many ticks a pulse spans. Key it on the **pulse ordinal** (always counted) and test with the existing `tickPatterns` in `tach_test.go` (10 ms, 7 ms, …): identical reading logs across patterns, and enabling `intermittent` at `loss=0` leaves the noise stream and readings byte-identical to the healthy run.

### Pitfall 7: Shared maps in events and snapshots (data race)
`Fault.Params` is a `map[string]float64`. `Event` values go to the broker (and then to many goroutines), `Snapshot` values are copied by `Snapshot()` but a shallow copy shares the map. Treat `Fault` as **immutable after construction** (new map per set/update) and deep-copy in `build()`; add a `-race` test that sets faults while many snapshots and watch streams read.

### Pitfall 8: `fault` events and engine stop ordering
`stopped()` emits after the bus is closed; `Emit` is the broker. After `stopAll` closes the broker `Publish` is a no-op, so the clears are best-effort at `sil down` and guaranteed at `sil sim restart` (broker outlives engines). The page's resync on `sim restarted` rebuilds from a fresh snapshot and history, which is correct only if the clears were recorded in the fault ring: assert `sim restart` ⇒ history shows the interval closed.

### Pitfall 9: Registry scan and non-literal codes
See Pattern 5. Also: a registered code that nothing uses fails the scan, so add `unknown_fault` to `codes.go` **in the same change** as its first call site and test.

### Pitfall 10: Control interface growth breaks every fake
`control.Control` gains three methods, so each fake must implement them: `tableFake` and `logsControl`/`fansControl` in `internal/control/control_test.go`, `fakeControl` in `internal/cli/cli_test.go`, `keyControl`/`recControl` in `internal/web/guard_test.go` (embedding makes `recControl` count changes only if its new methods increment `changes`), and `bench` in `uitest/bench_test.go`. `TestCSRFCoversEveryMutatingRoute` keeps a `reads` allow-list: add `"faults": true`, otherwise the test fails with "a GET that is not on the read-only list". [VERIFIED: internal/web/guard_test.go:194 `reads := map[string]bool{"status": true, "fans": true, "history": true, "watch": true, "logs": true, "watch.ws": true}`]

### Pitfall 11: The page's WebSocket kind filter
`app.js` connects with `"/ws?kind=" + KINDS` where `KINDS = "duty,rpm,tach,state,fan,load,button,env,leds,firmware,sim,sample"` [VERIFIED: ui/web/js/app.js `const KINDS = ...`]. If `fault` is not added, no fault event ever reaches `store.js` or `plot.js`, and every test that drives the bench through `Emit` still passes while the real page is blind. Add `fault` and have `uitest/parity_test.go`'s event table cover it.

### Pitfall 12: History join and held frames
`app.js` holds `sample` frames in `join.held` until `GET /api/v1/history` answers, then replays those with `seq > res.seq`. `fault` frames that arrive during the join must be held the same way (UI-SPEC: "Live fault events that arrive in between … are drawn once history is in"), and `loadHistory` must **replace** the marks as it replaces the rings. `HELD_MAX` (3000) counts both. `failJoin` must also clear marks.

### Pitfall 13: `Set` during a restart gap vs a fault op during a restart gap
`Set` in a gap "stands" because the recorded inputs/fans seed the next engine. A fault op has nothing recorded and sim restart clears faults, so in a gap it must fail rather than answer success for a change that vanishes (Pattern 7). Recommended answers: set → `engine_failed` message "the simulator engine is not running; nothing was applied" with `detail.restarting=true`; clear → success with empty `changed` (the restart already cleared everything; teardown idempotence, D-04). Resolved as recommended (Open Question 2, CONTEXT D-21).

### Pitfall 14: Layout test baselines
UI-SPEC moves `TestLayoutDesktop` from 1280x720 to 1278x1308 and 2560x1305 and keeps a 1280x720 "scrolls but scope >= 128" assertion. The `uitest` Chrome is launched once at 1280x720 in `TestMain` [VERIFIED: uitest/harness_test.go `Width: 1280, Height: 720`], so the planner must resize per test (CDP device metrics) or launch a second browser; do not change the global size for the other uitests.

## Code Examples

All examples are **proposed new code**, not existing code.

### Pattern 7: `applyChange` extraction (keeps the 03.1 invariants)

```go
// applyChange is the body Set always had, shared with the fault operations. It never takes opMu.
// mode.gapKeeps is true for a change that is recorded (Set): an ErrStopped in a restart gap stands
// because the record seeds the next engine. A fault change has no record, so a gap refuses it.
func (s *supervisor) applyChange(ctx context.Context, change engine.Change, gapKeeps bool) (engine.ApplyResult, error) {
	if s.isStopping() {
		return engine.ApplyResult{}, errStopping()
	}
	if err := ctx.Err(); err != nil { // a caller that is already gone changes nothing
		return engine.ApplyResult{}, err
	}
	s.inMu.Lock()
	defer s.inMu.Unlock()
	prevIn, prevFans := s.inputs, slices.Clone(s.fans)
	rollback := func() { s.inputs = prevIn; copy(s.fans, prevFans) } // element-wise: F1
	// record: exactly Set's current temperature/humidity/fans writes (no-ops for a fault change)
	actx, acancel := s.withDown(context.WithoutCancel(ctx))
	defer acancel()
	res, err := s.currentEngine().Do(actx, change)
	switch {
	case err == nil:
		return res, nil
	case errors.Is(err, engine.ErrStopped):
		s.mu.Lock()
		gap, stopping := s.engGap, s.stopping
		s.mu.Unlock()
		if gap && gapKeeps {
			return engine.ApplyResult{}, nil // Set stands (F3 documented)
		}
		rollback()
		if stopping || isDown(s.downReq) { // F2
			return engine.ApplyResult{}, errStopping()
		}
		return engine.ApplyResult{}, apperr.Infra("engine_failed", "the simulator engine is not running; nothing was applied", nil)
	case actx.Err() != nil: // F6: only a shutdown cancels actx
		rollback()
		return engine.ApplyResult{}, errStopping()
	default:
		rollback()
		return engine.ApplyResult{}, err
	}
}
```

Rules for the extraction (each is pinned by an existing test, so the refactor is red/green checkable): parse and validation stay **outside** `inMu` (it loads fan TOML; F1 notes `parseNumber`/`parseSet` read `len(s.fans)` unlocked, safe only because the slice header is never reassigned after `Serve`); `Apply` keeps running on `withDown(context.WithoutCancel(ctx))`; lock order stays `opMu -> inMu -> mu`; the `ErrStopped` arm reads `engGap` **under `mu`**; the doc comment of `Set` ("never takes opMu, waits on inMu while SimRestart seeds and starts the next engine") moves to `applyChange`. Land the extraction as its own commit with `Set` rewritten on top and **no behaviour change**, run the four pinned tests under `-race -count=50`, and only then add the fault operations. [VERIFIED: internal/supervisor/supervisor_test.go:561 `TestSetRollbackDoesNotRaceSet`, :615 `TestSetInTheShutdownWindowIsStopping`, :667 `TestSetCancelledByShutdownRollsBack`, :705 `TestSetAndSimRestartKeepRecordAndEngineEqual`, :803 `TestSetInARestartGapIsKept`]

### `model.FaultKinds` table shape

```go
// FaultKind is one row of the table: the identity of a fault. Names, labels and numbers are the
// planner's call (Assumptions A1-A3); the shape is what matters.
type FaultKind struct {
	Kind, Label, Group, Description string
	Params                          []FaultParam
}
type FaultParam struct {
	Name              string
	Default, Min, Max float64
	Integer           bool // wrong_ppr
}
// Fault is an active fault. Immutable after construction (Pitfall 7).
type Fault struct {
	Kind   string             `json:"kind"`
	Params map[string]float64 `json:"params"` // always present, possibly empty
}
```

Recommended initial rows (all `[ASSUMED]`, Assumptions Log A1): `stuck`, `frozen`, `no_start` (no params); `late_start{start_duty 0.15 [0,0.9], delay_s 3 [0,30]}`; `degraded{max_rpm 0.7 [0.1,1], tau 2 [1,10]}`; `tach_dead`; `wrong_ppr{ppr 4 [1,16] integer}`; `intermittent{loss 0.3 [0.01,0.95]}`; `unplugged`. Labels: `STUCK FROZE NOSTR LATE DEGR DEAD PPR INT UNPLG` (UI-SPEC defaults). Table order = key order; group order = order of first appearance (MECH, TACH, PLUG), so keep MECH rows contiguous.

### Broker fault ring + base fold

```go
// recordFault runs inside Publish under b.mu. When the ring is full the evicted event is folded
// into base and its t raises the horizon, so the faults active at the cut (faults_from, A9) stay
// exact for a fault older than the ring.
func (b *Broker) recordFault(ev Event) {
	if b.faultN == FaultHistoryCap {
		old := b.faultRing[b.faultStart]
		foldActive(b.base, old) // set/update: base[port,kind]=old; clear: delete
		b.horizon, b.evicted = max(b.horizon, old.T), true
		b.faultStart = (b.faultStart + 1) % FaultHistoryCap
		b.faultN--
	}
	b.faultRing[(b.faultStart+b.faultN)%FaultHistoryCap] = ev
	b.faultN++
}
```

### plot.js hook sketch (layering per UI-SPEC)

```js
// inside makeScope(): hooks.drawAxes gets a second function (under the traces), hooks.draw is new.
hooks: {
  drawAxes: [centreLines, (u) => drawFaultBands(u, marksOf(port), tmaxOf(ring))],
  draw: [(u) => drawFaultFlags(u, marksOf(port))],
},
```
Colour from `getComputedStyle(document.documentElement).getPropertyValue("--fault")` at draw time with a fallback constant, like `channelColor` and `FALLBACK_COLOR`; no hex literal elsewhere; clip with `ctx.rect(u.bbox...)` + `ctx.clip()`.

### kong grammar (probed this session with the repo's kong v1.17.0 offline)

```go
type FaultCmd struct {
	Set   FaultSetCmd   `cmd:"" help:"Switch a fault on (or change its parameters): sil fault set PORT KIND [key=value ...]."`
	Clear FaultClearCmd `cmd:"" help:"Clear faults: a kind, a whole port, or (no port) every port."`
	List  FaultListCmd  `cmd:"" help:"Print the fault catalog and the active faults per port."`
}
type FaultSetCmd struct {
	Port     int      `arg:"" help:"Port number."`
	Kind     string   `arg:"" help:"Fault kind (see sil fault list)."`
	Params   []string `arg:"" optional:"" name:"key=value" help:"Fault parameter."`
	Instance string   `name:"instance" short:"i" help:"..."`
}
type FaultClearCmd struct {
	Port     *int   `arg:"" optional:""`
	Kind     string `arg:"" optional:""`
	Instance string `name:"instance" short:"i"`
}
```
Probe output: `fault clear` parsed with `Port == nil`; `fault clear 0` parsed with `Port` pointing at 0 (so the server, not the CLI, rejects port 0); `fault clear x` failed with `expected a valid 64 bit int but got "x"` (which `Execute` turns into `invalid_argument`); `fault set 1 degraded max_rpm=0.7 tau=2` filled `Params`. [VERIFIED: probe run in the scratchpad against the repo's kong v1.17.0 with `GOPROXY=off`.] Split `key=value` at the first `=` and send values as JSON strings exactly as `SetCmd.Run` does.

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|--------------|--------|
| Faults survive a sim restart and are recorded in `supervisor.fans` (research ARCHITECTURE.md §3) | Cleared by `sim restart` and `sil down`, kept across `fw restart`, engine-only | roadmap decision FAULT-09 | no supervisor record; `stopped()` emits clears |
| 1280x720 no-scroll baseline | 1278x1308 and 2560x1305 baselines | UI-SPEC 2026-11-12 | `TestLayoutDesktop` changes |
| Loads row at 16 px | 14 px (4-size type scale) | UI-SPEC | one CSS rule + comment |

**Deprecated/outdated:** the `Wear`, `tach_ppr`, `start_delay` names of the ARCHITECTURE.md sketch; CONTEXT.md's kind names win.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | Param names, defaults and ranges: `late_start{start_duty 0.15 [0,0.9], delay_s 3 [0,30]}`, `degraded{max_rpm 0.7 [0.1,1], tau 2 [1,10]}`, `wrong_ppr{ppr 4 [1,16], integer}`, `intermittent{loss 0.3 [0.01,0.95]}` | Code Examples | Part of the CLI/JSON surface agents script against (D-08 "costly"); confirm before the plan locks them |
| A2 | An omitted param on a repeat `set` takes its **default** (not its current value) | Pattern 3 | `sil fault set 1 degraded tau=3` resets `max_rpm` to 0.7; a user might expect "keep current" |
| A3 | Re-setting an active kind with identical params is a silent no-op (no event, `changed: []`) | Pattern 3 | A test expecting an `update` event on every set would hang; D-03 says "new params" |
| A4 | `intermittent` on an ideal-tach fan scales by `1-loss` (expected value). **Superseded 2026-11-12 (maintainer, CONTEXT D-09 amendment):** a seeded per-gate keyed-hash jitter in its own domain, mean 1-loss, never above 1; no documented limit | Pattern 2 | Ideal fans have no pulse train; a deterministic thinning differs from the pulse-drop behaviour on tach fans |
| A5 | `late_start` clamps the effective start duty at 1; `degraded` freezes the coast tau | Pattern 1 | Behavioural details D-08 does not state |
| A6 | New code `unknown_fault` (ExitFailed) rather than reusing `invalid_argument` | Pattern 5 | Discretion item; costs one registry line and a test |
| A7 | A fault `set` in a SimRestart gap answers `engine_failed` (exit class 2) and a `clear` there succeeds with no change. **Confirmed by the maintainer 2026-11-12 (CONTEXT D-21).** | Pitfall 13 | A transient condition reported as an infra error; alternative is waiting for the next engine (more code) |
| A8 | One reply type `{"results":[{port,faults,changed}]}` for set, clear and clear-all | Pattern 5 | Deviates from the literal single-object example of D-16 (allowed: "shape at Claude's discretion") |
| A9 | Fault ring size 1024 events and fault events carrying `ID`=kind, flat `Action`/`Params`/`Reason` fields on `events.Event` | Pattern 4 | When more than 1024 fault events were published after a window's start, the window reaches events evicted from the ring. The fault part of the reply then starts at `faults_from` (1 µs after the largest evicted t) instead of at the window start, and `faults` and `faults_at_start` are exact for that instant. `faults_from` equals the window start whenever nothing inside the window was evicted. (An earlier version of this row said active-at-start stays exact at the window start in that case. It does not, because the base then already holds events at or after the window start.) **Superseded 2026-11-12 (maintainer, CONTEXT D-19 amendment "Always exact"):** retention is by time (300 s, the sample history and the longest API window), never by count; `faults_from` always equals the window start; a `FaultHistoryMax` safety valve refuses new sets with `fault_history_full` instead of dropping history (plan 05-09) |
| A10 | `stuck` locked-rotor power uses `Datasheet.PowerW` (the value at `RefRPM`) as "datasheet max" | Pattern 1 | D-11 calls it "an approximation" already; confirm acceptable |

## Open Questions (RESOLVED)

1. **Supervisor-side fault record: yes or no?**
   - What we know: CONTEXT code_context said "Fault state is recorded here [supervisor]" (since corrected). FAULT-09 clears faults on sim restart and keeps them across fw restart, which never touches the engine. The only engine replacement is `SimRestart`.
   - What was unclear: whether the maintainer wanted a supervisor record for some reason not visible in the lifecycle rules.
   - Recommendation: engine-only. It removes a second source of truth, and `applyChange` then needs no fault recording.
   - **RESOLVED (maintainer, 2026-11-12): engine only.** Faults live in the engine's plants and the supervisor keeps no record. Recorded as CONTEXT D-20; 05-01 builds it.
2. **Gap behaviour for fault `set`.**
   - Recommendation: refuse (A7). The alternative (wait, bounded, for the new engine in `s.slot`) costs a poll loop and an extra timeout path. That is not worth it for a case only concurrent callers can reach.
   - **RESOLVED (maintainer, 2026-11-12): refuse set, no-op clear.** In a SimRestart gap, `fault set` answers `engine_failed` with detail `{restarting: true}`, and `fault clear` succeeds with nothing changed (`faults: []`, `changed: []` per covered port). Recorded as CONTEXT D-21. 05-01 implements set, 05-08 implements clear, and 05-03 tests both.
3. **Should `sil fault list` and `status` also show the instance-level catalog version?** Not needed.
   - **RESOLVED: skip.** No plan adds a catalog version, and the catalog is read from `model.FaultKinds` on every call.

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| Go toolchain | everything | ✓ | go1.27.3 linux/amd64 | — |
| google-chrome | `make test-ui` | ✓ | `/usr/bin/google-chrome` | `SIL_CHROME` |
| docker | `make e2e`, `make test-cpp-image` | ✓ | Docker Engine 29.9.3 | — |
| ESPHome image | e2e firmware builds | ✓ | `ghcr.io/esphome/esphome:2026.10.1` present locally | — |
| g++ | `make test-cpp` (part of `make check`) | ✓ | `/usr/bin/g++` | `make test` alone does not need it |

**Missing dependencies with no fallback:** none found. **Missing dependencies with fallback:** none.

## Validation Architecture

> `.planning/config.json` has `workflow.nyquist_validation: false`; this section is included because the orchestrator asked for it explicitly.

### Test Framework
| Property | Value |
|----------|-------|
| Framework | Go stdlib `testing` (+ `-race`); browser tests via `internal/cdptest` over headless Chrome (build tag `sil_ui`); e2e under tag `sil_e2e` |
| Config file | `Makefile` (no test config files) |
| Quick run command | `make test-pkg PKG=./internal/model RUN='Fault'` (swap `PKG`/`RUN` per package) |
| Full suite command | `make check` (fmt-check, vet, `go test -race -count=1 ./...`, test-cpp); then `make test-ui` and `make e2e E2E_RUN=Fault` |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| FAULT-02 | stuck: rpm 0 in one step at any duty, locked-rotor power, clear restarts via start logic; frozen holds rpm, tach path keeps pulsing | unit | `make test-pkg PKG=./internal/model RUN='TestFault(Stuck|Frozen)'` | ❌ Wave 0 `internal/model/faults_test.go` |
| FAULT-03 | late start raises start duty/delay; no_start refuses from standstill, running fan keeps running | unit | `make test-pkg PKG=./internal/model RUN='TestFault(LateStart|NoStart)'` | ❌ Wave 0 |
| FAULT-04 | tach_dead 0 reading with non-zero airflow/power; wrong_ppr scales by ppr/2 (tach and ideal fans); intermittent drops pulses, tick-pattern independent, noise stream unchanged | unit | `make test-pkg PKG=./internal/model RUN='TestFault(TachDead|WrongPPR|Intermittent)'` | ❌ Wave 0 |
| FAULT-05 | unplugged: rpm 0, airflow/power 0 (not null), other faults kept and re-applied on replug | unit + engine | `make test-pkg PKG=./internal/model,./internal/engine RUN='Unplug'` | ❌ Wave 0 |
| FAULT-06 | degraded lowers max rpm and slows response; clear relaxes with healthy taus | unit | `make test-pkg PKG=./internal/model RUN='TestFaultDegraded'` | ❌ Wave 0 |
| FAULT-07 | rows exist, CLI parses, errors carry registered codes, parity | unit | `make test-pkg PKG=./internal/cli RUN='TestOperationsCLI|Fault'` ; `make test-pkg PKG=./internal/apperr` ; `make test-pkg PKG=./internal/control` | rows: ✅ `operations_test.go` (auto); new Fault tests ❌ Wave 0 |
| FAULT-07 (CSRF) | `fault.set`/`fault.clear` refuse cross-origin; `faults` on the read-only list | unit | `make test-pkg PKG=./internal/web RUN='TestCSRFCoversEveryMutatingRoute'` | ✅ (edit `reads`) |
| FAULT-08 | `ports[n].faults` in status and WS snapshot are equal; every change emits one `fault` event (set/update/clear/replace) before the reply | unit | `make test-pkg PKG=./internal/supervisor RUN='TestSnapshotEqualsStatus|Fault'` ; `make test-pkg PKG=./internal/engine RUN='Fault'` | snapshot test ✅ (extend); new ❌ Wave 0 |
| FAULT-09 | kept across fw restart; cleared (with events) by sim restart, down, fan swap | supervisor + e2e | `make test-pkg PKG=./internal/supervisor RUN='Fault'` ; `make e2e E2E_RUN='TestFault'` | ❌ Wave 0 |
| FAULT-09 (3.1 invariants) | Set/SimRestart concurrency intact after `applyChange` extraction | unit, race | `go test -race -count=50 -run 'TestSet(RollbackDoesNotRaceSet|InTheShutdownWindowIsStopping|CancelledByShutdownRollsBack|AndSimRestartKeepRecordAndEngineEqual|InARestartGapIsKept)' ./internal/supervisor/` | ✅ existing |
| FAULT-10 | key bank built from catalog; lit iff in `ports[i].faults`; press sets with defaults; menu applies/clears; all calls are LAN rows | browser | `make test-ui UI_RUN='Fault'` ; `make test-pkg PKG=./ui RUN='TestJSOpsInOperations'` | ❌ Wave 0 `uitest/faults_test.go`; `ui_test.go` ✅ |
| FAULT-11 | bands/lanes/flags drawn from history + live events; marks equal before and after reload; pruned at 62 s | browser | `make test-ui UI_RUN='Fault|Plot|Layout'` | ❌ Wave 0 |
| History | fault events and active-at-start exact at `faults_from`, which equals the window start unless the window reaches evicted events (A9) | unit | `make test-pkg PKG=./internal/events RUN='Fault'` | ❌ Wave 0 |
| Firmware-visible | real firmware sees stuck/dead/wrong ppr via `portN.rpm` | e2e | `make e2e E2E_RUN='TestFault'` | ❌ Wave 0 `e2e/faults_test.go` |

### Sampling Rate
- **Per task commit:** `make test-pkg PKG=<touched package> RUN=<new tests>` plus `make vet`
- **Per wave merge:** `make check`
- **Phase gate:** `make check`, `make test-ui`, `make e2e E2E_RUN='Fault|Restart|Watch'`, then `/gsd-verify-work`

### Wave 0 Gaps
- [ ] `internal/model/faults_test.go` (per-kind, stacking, bit-identity of the healthy path, hold-fan state, tick-pattern independence)
- [ ] `internal/engine` fault tests (replace/update/no-op events, swap clears, `stopped()` clears, status-after-Apply)
- [ ] `internal/events` fault ring + base fold tests
- [ ] `internal/supervisor` fault tests incl. gap behaviour and a race test beside `TestSetAndSimRestartKeepRecordAndEngineEqual`
- [ ] `internal/cli` fault grammar tests (`fault clear` no port, port 0, bad port text)
- [ ] `uitest/faults_test.go`, `e2e/faults_test.go`, extension of `uitest/parity_test.go` events table and `uitest/layout_test.go` viewports
- [ ] Fakes: `tableFake`/`logsControl`/`fansControl` (control_test), `fakeControl` (cli_test), `recControl` (web guard_test), `bench` (uitest)

## Security Domain

> `security_enforcement` is enabled (absent/true), ASVS level 1, block on high.

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | no (LAN API is unauthenticated by design; documented residual) | — |
| V3 Session Management | no | — |
| V4 Access Control | yes | the `LAN` flag on the row; `fault.*` are LAN rows like `set`; `down`/`sim.restart`/`fw.restart` stay socket-only |
| V5 Input Validation | yes | `parseNumber` (finite decimals only), table-driven range checks from `FaultKinds`, `DisallowUnknownFields`, 64 KiB body cap, unknown params refused (bounds the `Params` map) |
| V6 Cryptography | no | — |
| V13 API / CSRF | yes | existing `web.Guard` (Host allowlist, `CrossOriginProtection`); `TestCSRFCoversEveryMutatingRoute` covers the new POST rows |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Cross-site request flips a fault from a browser on the LAN | Tampering | existing CSRF guard; new rows are POST (a GET row that mutates would bypass it, so `faults` is read-only) |
| NaN/Inf/huge numbers poison the model (`tau`, `loss`, ppr) | Tampering/DoS | finite-only parse, range check before apply; `intermittent` loss capped below 1; `ppr` bounded and integer |
| Unbounded `params` map or event flood from repeated sets | DoS | unknown keys refused; one set emits at most 2 events; broker queues are bounded and report `lagged`; fault ring bounded (1024) |
| Shared mutable map across goroutines | Tampering/DoS (data race) | immutable `Fault`, deep copy in `build()` (Pitfall 7), `-race` tests |
| Page renders server text | XSS | the page already shows server messages via `textContent`; use `textContent` for catalog labels, descriptions, param names; keep `style-src 'self'` and no inline style |

## Sources

### Primary (HIGH confidence, read this session)
- `/home/claude/esphome-sil/internal/model/{plant,fan,curve,noise,tach,derive}.go`: the overlay seams (`advance` call sites, `Initial`, `segment`, `stepTach`, `BoardPPR`, `z`/`mix`/`unit`, `Outputs`)
- `/home/claude/esphome-sil/internal/engine/engine.go`: `Change`, `PortState`, `Snapshot`, `build`, `emit*`, `handleApply`, `stopped`, `Apply`
- `/home/claude/esphome-sil/internal/supervisor/supervisor.go`: `Set`, `SimRestart`, `engGap`, `parseSet`, `parseNumber`, `statusFrom`; `history.go`, `watch.go`
- `/home/claude/esphome-sil/internal/events/events.go`: `Kinds`, `Event`, `Broker`, history ring
- `/home/claude/esphome-sil/internal/control/{operations,control}.go`, `internal/apperr/codes.go`, `internal/web/guard_test.go`, `internal/cli/{cli,operations_test}.go`
- `/home/claude/esphome-sil/ui/web/{index.html,js/api.js,store.js,app.js,plot.js,ring.js,view.js}`, `ui/web/vendor/uPlot.iife.min.js` (hook order), `uitest/harness_test.go`, `uitest/bench_test.go`
- `.planning/milestones/v0.1.0-phases/03.1-*/03.1-CONCURRENCY-REVIEW.md` (F1-F7 and the pinned tests)
- `.planning/research/ARCHITECTURE.md` §3-4 and `.planning/STATE.md` decisions
- Probe: kong v1.17.0 optional `*int` positional, run offline in the scratchpad
- Context7 `/leeoniya/uplot` 1.6.32: `valToPos(..., true)`, `bbox`, hook usage

### Secondary / Tertiary
- none; no web search was needed (no external library is introduced).

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH, no new packages
- Architecture (model overlay, engine, supervisor extraction): HIGH, derived from the code and the 03.1 review
- Fault parameter values and a few edge behaviours: MEDIUM, listed in the Assumptions Log
- UI mark drawing: HIGH on hook order and units (verified in the vendored file), MEDIUM on exact pixel layout (UI-SPEC says the planner tunes two offsets against a screenshot)
- Pitfalls: HIGH

**Research date:** 2026-11-12
**Valid until:** 2026-12-12 (internal code; stable unless Phase 4 follow-ups land)
