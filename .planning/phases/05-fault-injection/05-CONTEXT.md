# Phase 5: Fault Injection - Context

**Gathered:** 2026-11-12
**Status:** Ready for planning

<domain>
## Phase Boundary

Runtime-switched fan faults per port, applied as a `model.Faults` overlay on the Phase 4 `model.Plant`: mechanical faults (stuck, frozen, no start, late start, degraded), tach faults (dead tach, wrong ppr, intermittent pulse loss) and unplug/replug. They are set, cleared and listed from `sil fault set/clear/list`, from three new `control.Operations` rows and from the web page (a pure client of those rows). They are visible in `sil status`, as `fault` events in `sil watch`, in `sil history`, and as marked intervals on each port's uPlot scope. They follow the fixed lifecycle of FAULT-09. The sim-bus stays protocol version 1, and nothing changes on the C++ side: every fault is expressible as the RPM value the Go side puts on `portN.rpm`.

Not in this phase: fault profile files (`fans/_faults/`), scheduled or time-varying faults, Lua (v0.4 stimulus work), the PWM-line-open fault (unverified Intel behaviour, see Deferred), any recording/fit/report (Phase 6) and hardware (Phases 7-8).

</domain>

<decisions>
## Implementation Decisions

### Fault kinds (names used below; exact spelling at Claude's discretion)
`stuck`, `frozen`, `no_start`, `late_start`, `degraded` (group MECH); `tach_dead`, `wrong_ppr`, `intermittent` (group TACH); `unplugged` (group PLUG). The kinds, their group, their params (default/min/max) and their description live in one `model.FaultKinds` table. That table is the identity of a fault, the way `control.Operations` is the identity of the API: validation, the catalog reply, CLI help and the page's key bank all read it.

### Stacking and clear rules
- **D-01:** Several faults can be active on one port at once, **one per conflict group**: MECH, TACH and PLUG. A mechanical and a tach fault combine (degraded + intermittent = a worn fan with a flaky connector). The model applies active faults in a fixed precedence (unplugged → mechanical → normal dynamics; tach faults act only on the tach path). — **Reversibility:** costly — the group structure shapes the FaultKinds table, the status `faults` list, the page's key bank and the scope lanes.
- **D-02:** Setting a fault that conflicts with an active one in the same group **replaces it**. Watch shows a clear event for the old fault and a set event for the new one, and the reply lists the replacement. This takes one call, with no clear-first step.
- **D-03:** Setting an already active kind with new params **updates the params in place**: one `fault` event carrying the new params. The active interval continues, so the scope shows no new band, only an update marker (D-17).
- **D-04:** Clear works **per kind** (`sil fault clear 1 stuck`), **per port** (`sil fault clear 1`) or **across all ports** (`sil fault clear` with no port, a teardown convenience). Clearing a kind that is not active is a **no-op that succeeds**, emits no event, and says in the reply that nothing changed. Clear is idempotent for test teardown.
- **D-05:** While a port is unplugged, its other faults **stay recorded and apply again after replug** (it is the same physical fan). A fan swap via `set portN.fan=ID` still clears every fault on that port with events (FAULT-09).

### Fault semantics and params
- **D-06:** `stuck` on a running fan: shaft rpm goes to **0 in one step** (blocked rotor). The firmware sees it in its next 1 s window. The fan stays at 0 at any duty.
- **D-07:** `frozen`: shaft rpm is **held at its value at set time** and duty is ignored. The **tach path keeps running normally** on the held speed (pulse quantisation and seeded noise), so the firmware sees a believable but unresponsive fan, not a bit-exact frozen reading.
  - **Amended 2026-11-12 (maintainer decision "Hold at 0 after replug"):** after an unplug and replug while `frozen` stays active, the fan does not go back to the rpm frozen held before the unplug. The replug starts from rest (D-12), and the active `frozen` (re-applied after replug, D-05) **holds that rest state**: 0 rpm at any duty, and zero tach, airflow and power as the rest state implies (null stays null without datasheet values, 04 D-16), until `frozen` is cleared. Clearing `frozen` then lets the fan start normally through its start rules (start duty and start delay from rest, D-12). The held state after a replug is the rest state the replug produces (`Initial(params)`), not the state at the time `frozen` was set.
- **D-08:** `degraded` and `late_start` are parameterised as **factors and offsets on the fan's own values**, so one parameter set works for any fan in the library. Example shapes: `degraded{max_rpm=0.7, tau=2.0}` scales the curve RPMs and multiplies the taus; `late_start{start_duty=+0.15, delay_s=+3}` adds to the fan's start duty and start delay. Every param has a default, min and max in FaultKinds, and an omitted param takes its default. — **Reversibility:** costly — param names and meaning are part of the CLI/JSON surface that agents and product-repo tests script against.
- **D-09:** `intermittent{loss}` drops **each pulse with probability `loss`**, decided by the existing stateless keyed hash (seed, port, pulse/sim-time). Readings jitter downward like a bad connector, reproducibly under the run seed. It needs its own hash domain/stream, so enabling it never shifts the tach-noise values (one stream per purpose).
  - **Amended 2026-11-12 (maintainer decision "Add seeded jitter"):** on an ideal-tach fan (schema 1, no `[tach]` table, so no pulse train to thin) `intermittent` also produces reproducible downward jitter under the run seed. Each 1 s tach gate gets a kept fraction from a seeded per-gate keyed hash of (seed, port, gate index), in its own hash domain in `noise.go` beside the pulse-ordinal domain, so no existing noise stream moves. The fraction averages 1 − loss and never exceeds 1, so a reading never lies above the shaft. This replaces the expected-value scaling by 1 − loss that research A4 had called a documented limit; that limit is gone.
- **D-10:** `no_start` and `late_start` set on a **running** fan: the fan **keeps running**, and the fault takes effect from the next standstill (duty below stop_duty → stopped → the start logic then refuses or delays the restart). The catalog description states this, so a test knows to stop the fan first.
- **D-11:** Airflow and power **follow the shaft rpm** via the fan laws under every mechanical fault, so degraded and frozen change them naturally. **`stuck` shows locked-rotor power**: `power_w` at the datasheet max (an approximation; real 4-pin fans then cut out), with airflow 0. `unplugged` is airflow 0 and power 0. Tach faults leave airflow and power unchanged (the fan spins fine; only the reading is wrong). Null stays null for fans without datasheet values (04 D-16).
- **D-12:** On clear, a mechanical fault **resumes from the current shaft state**: stuck (at 0) → the normal start logic from rest (start duty + delay); frozen → normal dynamics from the held rpm toward the duty's target; degraded → relaxes to the healthy curve with the normal taus. Clearing `unplugged` (replug) starts from rest at the current duty, the same as today's fan replug.
- `tach_dead` reports 0 rpm while the shaft spins. `wrong_ppr{ppr}` overrides the fan's ppr on the tach path, so the firmware's reading scales by ppr/2. Both are fixed by the roadmap and are restated here only for completeness.

### CLI and JSON API grammar
- **D-13:** Params are passed as trailing **key=value pairs**: `sil fault set 1 degraded max_rpm=0.7 tau=2`, matching `sil set`. An unknown param answers the existing `unknown_key`, and an out-of-range param `value_out_of_range`. An unknown kind gets a registered code (prefer reuse; a new `unknown_fault` only if nothing fits), and a bad port uses the existing code path. Keep new apperr codes minimal.
- **D-14:** **`sil fault list`** (one `faults` row, `GET /api/v1/faults`, LAN) returns the **FaultKinds catalog** (kind, group, description, params with default/min/max) **plus the active faults per port**. Agents discover kinds from it, and the page builds its key bank from it. Active faults also appear in `sil status` (`ports[n].faults`, additive, status schema stays 1).
- **D-15:** **One port per call** for `set`. Each call is one shared `applyChange` (extracted from supervisor `Set`, keeping the 03.1 concurrency fixes), one reply and one clear error. `clear` with no port (D-04) is the only multi-port operation.
- **D-16:** A successful `set`/`clear` prints, read after Apply, **the port's resulting fault list plus what changed**: `{port, faults:[{kind, params}], changed:[{kind, action: set|update|clear|replaced}]}`. The clear-all form returns the same per port. The shape is at Claude's discretion beyond these fields.
- **D-16a:** The `faults`, `fault.set` and `fault.clear` rows are **LAN: true**, like `set` and `press`, behind the existing Host allowlist and CSRF guard, so the page works from another machine. They are covered by `TestCSRFCoversEveryMutatingRoute` and `TestOperationsCLI` without new guard code.

### Fault state and the restart gap (maintainer decisions 2026-11-12, answering research Open Questions 1 and 2)
- **D-20:** Active faults live **only in the engine's plants**. The supervisor keeps **no fault record**: there is no field beside `fans`, and nothing about faults is seeded into a new engine. `sil fw restart` never touches the engine, so faults survive it. `sil sim restart` and `sil down` replace or stop the engine, which announces the clears (FAULT-09). `applyChange` records nothing for a fault op. Confirmed by the maintainer on 2026-11-12; this replaces the earlier code_context wording that fault state is "recorded" in the supervisor. — **Reversibility:** reversible — an internal storage choice behind the same CLI/JSON surface.
- **D-21:** In a `sil sim restart` gap, **`fault set` is refused and `fault clear` is a no-op that succeeds**. Set answers `engine_failed` (exit class 2) with detail `{restarting: true}` and a message saying that a restart clears every fault and nothing was applied. Clear answers success with `faults: []` and `changed: []` for each covered port, because the restart clears everything anyway (teardown idempotence, D-04). A shutdown still answers `stopping` for both. Confirmed by the maintainer on 2026-11-12. — **Reversibility:** reversible — waiting for the next engine could be added later behind the same codes.

### Web page: controls and scope marks
- **D-17:** Fault controls are a **scope-style front panel** per port panel (Tektronix MSO idiom, user's request). A small bank of **backlit keys, one per kind, grouped in bezel sections MECH / TACH / PLUG**, sits under the fan select. Unlit = off; lit (glow in the fault colour) = active. **The lit state comes only from `ports[i].faults` in the server snapshot**: the page never lights a key on its own. Pressing an unlit key sets that fault with default params (and the server's replace rule darkens the lit key in the same group). Pressing a lit key opens a **side menu** (the Tek bezel-menu idiom) with small number inputs, pre-filled with the current params and bounded by catalog min/max, plus Apply (an in-place update) and Clear. The server still validates; the page only sends. Key abbreviations (e.g. STUCK, FROZE, NOSTR, LATE, DEGR, DEAD, PPR, INT, UNPLG) are at Claude's discretion.
- **D-18:** Each port's scope marks fault intervals as **translucent shaded bands, one lane per conflict group** (MECH, TACH, PLUG can overlap), from set to clear and open-ended while active. **Small inverted triangle flags** sit on the top graticule edge at each set, clear and param update, labelled with the key abbreviation (Tek search-mark idiom). The band colour matches the lit key. Drawn in a uPlot draw hook, styled through CSS tokens (CSP `style-src 'self'`, no inline style).
- **D-19:** **Marks survive a page reload.** `sil history` / `GET /api/v1/history` also return the `fault` events inside their window **plus the faults active at the window start**, so a reloaded page draws the same bands and the page derives nothing it was not told. — **Reversibility:** reversible — additive history fields.
  - **Amended 2026-11-12 (maintainer decision "Always exact"):** the fault history is **exact for every window the page or the API can request** (0 < window_s <= 300). Fault events are retained by **time**, at least as long as the sample history covers (300 s), and never dropped by a fixed count: an event leaves the retained list only once it is older than both the oldest sample and the newest sample minus 300 s, and is then folded into the per-(port, kind) state that windows start from. So `faults` holds every fault event at or after the window start, `faults_at_start` is the true set active at the window start, and a reload always redraws exactly the marks the live page drew. `faults_from` stays in the reply and **always equals the window start**; the earlier behaviour in which it moved forward after a toggle flood is removed.
  - Memory grows only under a toggle flood and is bounded by a generous, documented and tested **safety valve**: when the retained fault events plus the events a change would add exceed `FaultHistoryMax` (32768, more than 100 fault events per second for the whole 300 s), a fault `set` or `update` is refused with the new registered code `fault_history_full` (exit 1, nothing applied, no event). Clears (explicit, fan swap, engine stop) always pass, so memory stays bounded at the cap plus the clears of the faults still active, and the history never becomes inexact. The refusal form of the valve and its one new code are the planner's choice at plan revision (the maintainer left the valve's form open; D-13's "keep new codes minimal" holds, since nothing existing fits). — **Reversibility:** reversible — the cap is a constant and the refusal an additive error path.

### Plan structure (maintainer decision 2026-11-12)
- 05-01 stays one 13-file task: the maintainer accepted that size for the phase's first end-to-end tracer, so it is not split further. Big plans are split instead: 05-05 into 05-05 (key bank tracer, key-state styles, layout baselines, parity) and 05-10 (the bank's E1 states); 05-06 into 05-06 (parameter menu) and 05-11 (scope marks, independent of the menu); the fault-history half of 05-04, which the D-19 amendment enlarged, into 05-09.

### Carried forward (already decided, not re-asked)
- Lifecycle (FAULT-09, roadmap decision): kept across `sil fw restart`; cleared by `sil sim restart` and `sil down`; cleared with a `fault` event on a fan swap; unplug is a fault and replug is its clear. This **supersedes** the research sketch in `.planning/research/ARCHITECTURE.md` §3, which had faults surviving a sim restart.
- Faults are a model-level overlay (`model.Faults` inside `Plant.Step`/`Frame`), never engine-side output hacks. Clear restores exactly the previous behaviour because loaded fan params are never edited.
- Fault changes travel through the engine's single inbox `Change` (new `Faults` field), emitting the `fault` event before `publish()` and the reply, so "status read after Apply shows the change" holds (02-05).
- Shaft `rpm` stays truth; `tach_rpm` is what the firmware sees (04 D-13). A stuck or unplugged fan is `state: stopped`, and the `faults` list is the truth (no new state enum).
- Sim-bus protocol 1; `protocol/PROTOCOL.md`, the bus vectors and `components/sim_bus` stay untouched.
- Noise and randomness come from the stateless keyed hash of (seed, port, sim-time bucket); no `math/rand` (lint); the seed comes from `sil up --seed` (04 D-15).

### Claude's Discretion
- Exact kind and param names, defaults and ranges (within D-08/D-09), e.g. `wrong_ppr` default 4, range 1-16.
- Precise reply JSON shape beyond D-16, and the event `Params` field shape.
- Key abbreviations, the fault colour token(s), pending-key feedback while a request is in flight, and side-menu layout.
- Whether `unplugged` shows any extra indicator on the port card beyond its lit key.
- Choice between reusing `invalid_argument` and adding `unknown_fault` for an unknown kind.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Scope and requirements
- `.planning/ROADMAP.md` §"Phase 5: Fault Injection": goal, success criteria 1-5, research note on `applyChange`
- `.planning/REQUIREMENTS.md`: FAULT-02 … FAULT-11
- `.planning/PROJECT.md`: constraints, out-of-scope (fault profile files, scheduled faults), Key Decisions

### Architecture research (v0.2.0)
- `.planning/research/ARCHITECTURE.md` §3 "Where do faults live", §4 "How do faults surface", the data-flow walk-through for `sil fault set 1 tach_dead`, Pattern 1 "Table is identity", Anti-Pattern 1. Note: §3's "faults survive sim restart" is superseded by FAULT-09.
- `.planning/research/FEATURES.md` §2.1 "Fault injection" table, §2.2 (PWM-line-open, severity ramp: deferred)
- `.planning/research/STACK.md`: separate random stream per purpose (tach dropout vs noise)
- `.planning/research/SUMMARY.md`: the build order for faults

### Prior phase decisions
- `.planning/phases/04-fan-model-v2/04-CONTEXT.md`: D-13 (rpm vs tach_rpm), D-14 (scope traces), D-15 (seed), D-16 (null, never a fake zero)
- `.planning/STATE.md` Decisions: 02-05 (supervisor fan list is the single source of ports), 03-04/03-05 (Operations identity, LAN policy, CSRF coverage), 03.1 (Set rollback F1/F2/F6, concurrency review), 04-06 (tach/load events forced after fan swap)
- `.planning/milestones/v0.1.0-phases/03.1-address-tech-debt-sim-restart-button-release-set-simrestart/03.1-CONCURRENCY-REVIEW.md`: the Set/SimRestart concurrency fixes, which must stay intact when `applyChange` is extracted

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- `internal/model/plant.go`: `Plant{Step, Frame, Reading, Shaft, Running}` is the place for the `Faults` overlay; `stepIdeal`/`stepTach` are the two paths a fault touches.
- `internal/model/noise.go`: the stateless keyed hash, reused with a new domain for intermittent pulse loss.
- `internal/model/derive.go`: airflow/power fan laws, extended for locked-rotor power (D-11).
- `internal/control/operations.go`: the `Operations` table; three new rows (`faults`, `fault.set`, `fault.clear`).
- `internal/cli/cli.go` `SetCmd`: key=value pair parsing, reused for fault params.
- `internal/apperr/codes.go`: `invalid_argument`, `unknown_key`, `value_out_of_range` for reuse.
- `ui/web/index.html` `<template id="port-panel">` with the `select.fan` built from `/api/v1/fans`: the key bank goes below it, built from `/api/v1/faults` the same way.
- `ui/web/js/plot.js`: uPlot instances with `hooks.drawAxes` already in use, which is where the fault bands and flags go.

### Established Patterns
- Table is identity (`control.Operations`, the apperr registry with its AST scan): `model.FaultKinds` follows it.
- Engine `Change` is one inbox event (`internal/engine/engine.go` `type Change`): add `Faults`; events are emitted before publish and reply.
- Supervisor `fans []engine.PortConfig` under `inMu` is the single source of every engine's ports, with element-wise rollback (03.1 F1). Fault state is **not** recorded here (D-20, maintainer confirmation 2026-11-12). Faults live only in the engine's plants, so a sim restart drops them by construction, unlike fans. An earlier version of this line said fault state was recorded in the supervisor; research Open Question 1 raised it, and the maintainer chose engine-only.
- The page is a pure client: `store.js` folds events into `ports[i]`, and `view.js` formats. Alpine reactive proxies must not wrap uPlot or ring buffers.
- CSP `style-src 'self'`: styling via `app.css` classes and tokens only.

### Integration Points
- `internal/supervisor/supervisor.go` `Set` → extract `applyChange`; new `SetFault` / `ClearFault` / `Faults`.
- `internal/events`: new `fault` kind with `Params`; history carries fault events plus active-at-window-start (D-19).
- `control.PortStatus.faults`; the `uitest` fake bench and the `control_test` fake must learn the new rows; new `e2e/faults_test.go` and `uitest/faults_test.go`.

</code_context>

<specifics>
## Specific Ideas

- The user wants the page to feel like a **Tektronix scope**: backlit front-panel keys that glow when active (a digital light-up button), bezel groups, side menus for parameters, search-mark triangles on the top graticule edge and shaded gate-style zones. Mockups agreed in discussion:

```
PORT 1  Arctic P12 [v]
┌ MECH ───────────────────────────────┐
│[STUCK][FROZE][NOSTR][LATE ][▓DEGR▓] │
├ TACH ───────────────┬ PLUG ─────────┤
│[DEAD ][PPR  ][▓INT▓]│[UNPLG]        │
└─────────────────────┴───────────────┘
 side menu (lit DEGR pressed): max_rpm [0.70]  tau [2.00]  [Apply] [Clear]

 ▼DEGR            ▼INT     ▼DEGR×
 ░░░░░░░░░░░░░░░░░░░░░░░░░░░░       MECH lane
                  ▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒▒ TACH lane
```

</specifics>

<deferred>
## Deferred Ideas

- PWM-line-open fault (fan runs at 100 % because of the internal pull-up): the Intel behaviour is unverified (FEATURES.md 1.1), so revisit when Phase 7/8 hardware can confirm it.
- Time-varying faults (wear ramp over sim time), scheduled faults and fault profile files: v0.4 stimulus work (PROJECT.md out of scope).
- Multi-port `set` (`1,3` / `all`): not needed now; scripts loop (D-15).

</deferred>

---

*Phase: 05-fault-injection*
*Context gathered: 2026-11-12*
*Amended: 2026-11-12. D-20 and D-21 were recorded from the maintainer's answers to research Open Questions 1 and 2, and the code_context line on supervisor fault state was corrected to match D-20.*
*Amended: 2026-11-12 (plan revision iteration 3). D-09 (seeded jitter on ideal-tach fans) and D-19 (always exact, time-based retention, safety valve) were extended from the maintainer's decisions, and the plan-structure decision was recorded.*
*Amended: 2026-11-12 (maintainer-authorised targeted revision after max iterations). D-07 was extended from the maintainer's decision "Hold at 0 after replug": a replug under an active frozen holds the rest state (0 rpm) until frozen is cleared.*
