---
phase: 05-fault-injection
reviewed: 2026-11-12T00:00:00Z
depth: standard
files_reviewed: 47
files_reviewed_list:
  - README.md
  - e2e/faults_test.go
  - e2e/web_faults_test.go
  - e2e/web_test.go
  - internal/apperr/codes.go
  - internal/cli/cli.go
  - internal/cli/cli_test.go
  - internal/control/control.go
  - internal/control/control_test.go
  - internal/control/operations.go
  - internal/engine/engine.go
  - internal/engine/faultkinds_test.go
  - internal/engine/faults_test.go
  - internal/events/events.go
  - internal/events/events_test.go
  - internal/model/derive.go
  - internal/model/faults.go
  - internal/model/faults_mech_test.go
  - internal/model/faults_tach_test.go
  - internal/model/faults_test.go
  - internal/model/noise.go
  - internal/model/plant.go
  - internal/model/tach.go
  - internal/supervisor/faults.go
  - internal/supervisor/faults_test.go
  - internal/supervisor/history.go
  - internal/supervisor/lifecycle_test.go
  - internal/supervisor/supervisor.go
  - internal/supervisor/watch_test.go
  - internal/web/guard_test.go
  - ui/ui_test.go
  - ui/web/app.css
  - ui/web/index.html
  - ui/web/js/api.js
  - ui/web/js/app.js
  - ui/web/js/faults.js
  - ui/web/js/plot.js
  - ui/web/js/store.js
  - ui/web/js/view.js
  - uitest/bench_test.go
  - uitest/faults_test.go
  - uitest/hold_test.go
  - uitest/layout_test.go
  - uitest/marks_test.go
  - uitest/parity_test.go
  - uitest/plot_test.go
findings:
  critical: 0
  warning: 2
  info: 5
  total: 7
status: issues_found
---

# Phase 5: Code Review Report

**Reviewed:** 2026-11-12
**Depth:** standard
**Files Reviewed:** 47
**Status:** issues_found

## Summary

I reviewed the fault-injection phase: the model overlay (`faults.go`, `plant.go`, `derive.go`, `noise.go`), the engine apply path and lifecycle clears, the broker's fault history and fold, the supervisor and control surface, the CLI verbs, and the page (`faults.js`, `plot.js`, `store.js`, `app.js`). I read the production code in full and traced the interactions that matter.

- **Model:** healthy-path bit-identity holds, because the fault branches are skipped rather than multiplied by 1. The gate and tach bookkeeping stay consistent across fault changes, and the pulse ordinal is keyed independently of the tick pattern.
- **Engine and supervisor:** the history valve checks before anything is applied, and fan swap and engine stop clear faults with events.
- **Broker:** the fold and the window arithmetic are consistent. The cutoff never exceeds a window start, and the fold is guarded.
- **Validation:** parameters are validated against the table, and the new routes are covered by the existing CSRF guard.
- **Page:** DOM is built with `createElement` and `textContent` only, so catalog strings are not an injection path.
- **Checks run:** `go vet ./internal/...` is clean. `go test` passes for model, events, control, engine and cli. I did not run the supervisor, e2e or uitest (browser) suites.

I found no blockers. The findings are one rendering defect in the scope marks and some minor robustness and maintenance points.

## Warnings

### WR-01: Fault flags that have left the 60 s window are drawn pinned to the left edge

**File:** `ui/web/js/plot.js:380` (`drawFlags`; the retention constant is `MARK_KEEP_S` at line 33)
**Issue:** The scope window is `WINDOW_S = 60`, but marks are retained for `MARK_KEEP_S = 62`. Intervals are clipped in `span()`, which returns null when `t1 < xmin`. Flags have no such guard: `drawFlags` computes `x = u.valToPos(Math.max(f.t, xmin), ...)` for every retained flag. A flag between 60 and 62 s old is therefore drawn as a triangle with a label at the left edge of the plot, and recorded in `faultMarkBoxes`. It looks like a fault event happening at the window start when the event is already off screen. The same happens for any flag older than the window while the ring is shorter than 62 s of retention. The `Math.max` makes sense for an interval start, not for a point event.
**Fix:**
```js
for (let i = m.flags.length - 1; i >= 0; i--) {
  const f = m.flags[i];
  if (f.t < xmin) {
    boxes[i] = null;          // keep indices aligned with m.flags; or build a filtered list
    continue;
  }
  const x = u.valToPos(f.t, "x", true);
  ...
}
```
Filter nulls before assigning `sc.boxes.flags`, and keep the `placed` overlap logic unchanged. Alternatively set `MARK_KEEP_S` to `WINDOW_S` if the extra 2 s of retention is not needed.

### WR-02: Clear endpoint treats `null`, `{}` and trailing garbage as "clear every port"

**File:** `internal/control/operations.go:301-319` (`opFaultClear`)
**Issue:** `Decode` reads one JSON value and ignores anything after it. A body of `null`, `{}`, or a valid object followed by junk is accepted. `null` and `{}` decode to the zero `FaultClearRequest`, which the supervisor reads as "clear all ports" (`parseFaultClear`, `Port == nil && Kind == ""`). Unknown fields are rejected, which is good. But a client that serialises an absent port as `null`, or a body corrupted after the first value, silently disables every fault on every port. This is the only multi-port mutating operation. The same trailing-data tolerance exists in `opSet` and `opFaultSet`, where the blast radius is one validated request.
**Fix:** After the decode, require end of input, and optionally reject `null`:
```go
if err := dec.Decode(&req); err != nil { ... }
if dec.More() { // or: if _, err := dec.Token(); err != io.EOF
	reply(w, nil, apperr.Failed("invalid_argument", "bad request body: unexpected data after the JSON value", nil))
	return
}
```
Keep the documented "empty body clears every port" rule, but make the explicit forms strict.

## Info

### IN-01: Stale phase-plan comments contradict the code

**File:** `internal/model/faults.go:61-63, 69, 74, 79, 88, 97, 102, 108, 114`; `internal/events/events.go:84-85`; `internal/control/control.go:508-510`
**Issue:** The `FaultKinds` doc says "Only stuck has behaviour in plan 05-01", and every row carries "behaviour comes with plan 05-02". All kinds are implemented now. `events.go` says fault_swap and engine_stopped "arrive with plan 05-04", and the `HistoryResult` doc says the fault lists are "filled by plan 05-09; until then both lists are empty". All of this is implemented in this phase, so the comments misstate current behaviour.
**Fix:** Delete the "plan 05-0x" notes. For `HistoryResult`, state the current contract: `Faults` and `FaultsAtStart` are always filled.

### IN-02: Fault history is not served while the sample ring is empty

**File:** `internal/events/events.go:324-326` (`HistoryWithFaults`); `evictFaults` at line 245
**Issue:** With `ringN == 0` the method returns empty `faults` and `atStart`, and `evictFaults` does nothing. A fault event published before the first sample is retained but never served, so the "exact for every window" claim has a hole. The window is about the first 100 ms of an engine, so the impact is negligible. A page that joins then has no interval for such a fault until a live event arrives.
**Fix:** Either document the exception in the method comment, or, with an empty ring, return the retained events with `from = 0`.

### IN-03: Plot marks stay hidden if the connection drops during the history join

**File:** `ui/web/js/app.js:96-103, 164-185`; `ui/web/js/plot.js` (`setMarksLoading`)
**Issue:** `startJoin` calls `setMarksLoading(true)`. If the socket is lost before the history reply, `lost()` sets `join = null` and returns, so `setMarksLoading(false)` is not called until the next `loadHistory` or `resetScopes`. While the link stays down the scopes show their samples but no marks. The next successful reconnect fixes it, so this is cosmetic.
**Fix:** In `lost()`, call `setMarksLoading(false)` when it clears an unfinished join, or leave as is, since the plot goes stale then anyway.

### IN-04: Test-only helpers are exported from production page modules

**File:** `ui/web/js/plot.js` (`marksFor`, `markSizes`, `faultMarkBoxes`)
**Issue:** `marksFor` also calls `pruneMarks`, so a test read mutates state.
**Fix:** Expose these through the existing `__plot` test hook rather than as module exports, or at least make `marksFor` read-only.

### IN-05: Selector built from catalog strings

**File:** `ui/web/js/faults.js:261, 339`
**Issue:** `keyOf` and `menuElement` interpolate `kind` and `port` into a CSS attribute selector without escaping. Kinds come from the server's own table, so there is no practical exposure. A kind containing `"` would throw a `SyntaxError` from `querySelector`.
**Fix:** Use `CSS.escape(kind)` or find the key by iterating `.fkey` elements and comparing `dataset`.

---

_Reviewed: 2026-11-12_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
