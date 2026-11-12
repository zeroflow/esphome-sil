---
phase: 05-fault-injection
plan: 11
subsystem: web-ui
tags: [javascript, uplot, fault-marks, canvas, history-join, uitest, headless-chrome]

requires:
  - phase: 05-fault-injection
    provides: "05-05 fault catalog (loadFaults, KINDS with fault) and bench fault methods; 05-09 exact fault history (HistoryWithFaults: faults, faults_at_start, faults_from)"
provides:
  - "plot.js: per-port fault intervals and flags in module scope (pushFault, setFaultCatalog, setMarksLoading, marksFor, faultMarkBoxes, markSizes), rebuilt from the history on every (re)connect"
  - "plot.js: wash and lane strips (drawAxes hook, under the traces) and labelled flags (draw hook, over them), clipped to the plot, 2 px minimum, newest label first, 62 s pruning, catalog fallback"
  - "app.js: fault frames held in the join list with the samples and replayed above the history seq"
  - "scope legend FAULT entry; legend top 24 px, timebase bottom 32 px"
  - "uitest/marks_test.go: ten TestFaultMarks* browser tests; bench History serves the broker's exact fault history"
affects: [05-06, 05-12]

actuals:
  tokens: 12600
  tasks: 2
  commits: 2
plan_head_before: ea8339d1e4ec5df94d5a5bf4d0b20de3c1cbe0ff
plan_head_after: d44de6e5587044b418bc353f702278bc2a175233

tech-stack:
  added: []
  patterns:
    - "Marks are read through a pruning view (marksFor) so two pages with the same samples and history compare equal whatever their fold order, which is what the reload-equality tests assert"
    - "Marks are drawn from uPlot hooks only (drawAxes for wash and lanes, draw for flags) and record their boxes for tests, so geometry is asserted without pixel sampling"
    - "Fault frames and sample frames share one held list during the history join, so seq order is kept"

key-files:
  created:
    - uitest/marks_test.go
  modified:
    - ui/web/js/plot.js
    - ui/web/js/app.js
    - ui/web/index.html
    - ui/web/app.css
    - uitest/bench_test.go
    - uitest/plot_test.go

key-decisions:
  - "Intervals and flags are stored without labels; the label is looked up in the catalog when read or drawn, so a catalog that arrives after the history (the two fetches run in parallel) relabels the marks on its next draw"
  - "marksFor prunes before it copies and returns intervals sorted by (t0, group, kind): a reload folds faults_at_start by the seq of each fault's latest event, a live page by the seq of its set, and only the canonical order makes the two equal"
  - "An added setMarksLoading(true) at every join start hides the marks (not the rings) until the history reply, so the E3 loading truth 'no fault marks until the history reply' holds on a reconnect too, where Phase 4 keeps the old traces on screen"
  - "Prune bound is the plan's tmax - 62 s (the history window), not the UI-SPEC's 'window start - 2 s' wording; they are the same 62 s span, and 62 s is what keeps the live marks equal to a reload's"

patterns-established:
  - "Pruned-view readers for module-scope structures that a reload must reproduce"

requirements-completed: [FAULT-11]

coverage:
  - id: D1
    description: "Each port's scope draws fault intervals from live fault events: wash, a lane strip per group (mech top, tach, plug bottom, 6 px, 2 px gaps), flags (filled set, outlined update, filled clear with the multiplication sign), all in --fault, open-ended while active"
    requirement: FAULT-11
    verification:
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksLive"
        status: pass
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksLanes"
        status: pass
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksFlags"
        status: pass
    human_judgment: false
  - id: D2
    description: "A reload (or reconnect) draws exactly the marks drawn before it, including a fault active before the window start from the left edge and after a flood of 1500 fault events; held fault frames are drawn once, above the history seq"
    requirement: FAULT-11
    verification:
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksReload"
        status: pass
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksHistoryJoin"
        status: pass
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksEmptyAndStale"
        status: pass
    human_judgment: false
  - id: D3
    description: "Edge rules: 2 px minimum width, newest-first label resolution, 18 events inside one sample interval, bounded state under a 600 s toggle soak, catalog fallback to kind-uppercased labels and seen-group lanes"
    requirement: FAULT-11
    verification:
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksMinWidthAndLabels"
        status: pass
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksManyInOneSample"
        status: pass
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksPruned"
        status: pass
      - kind: automated_ui
        ref: "uitest/marks_test.go#TestFaultMarksCatalogFallback"
        status: pass
    human_judgment: false
  - id: D4
    description: "Scope chrome: static FAULT legend entry (24 x 8 swatch in --fault at 60 %), legend at top 24 px and timebase at bottom 32 px so flags and lanes stay free"
    requirement: FAULT-11
    verification:
      - kind: automated_ui
        ref: "uitest/plot_test.go#TestScopeStyle"
        status: pass
    human_judgment: true
    rationale: "Whether the two offsets look right is a visual judgment; the screenshot of TestFaultMarksLanes (SIL_UI_SHOTS) shows the wash, the three strips and the flags clear of the legend and timebase, but the maintainer's human check of the tuning is still open"

duration: 55min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 11: Scope fault marks Summary

**Each port's uPlot scope draws when and where a fault was active (violet wash, one lane strip per fault group, set/update/clear flags with labels) from server fault events only, and a reload redraws the identical marks from the broker's exact fault history.**

## Performance

- **Duration:** about 55 min (start time was not captured at run start; estimate)
- **Completed:** 2026-11-12T15:35Z
- **Tasks:** 2
- **Files modified:** 7 (1 created)

## Accomplishments

- Task 1 (tracer): the live-plus-history path for one interval. `pushFault` folds a fault event into module-scope intervals and flags; `loadHistory` replaces them from `faults_at_start` (an open interval from the fault's own time) and `faults`; `app.js` holds fault frames with the samples during the join and replays those above the history seq; the bench serves `HistoryWithFaults`. `TestFaultMarksLive`, `Reload` (including 1500 events inside the window and a fault set 70 s before the newest sample, drawn from the left edge) and `HistoryJoin` pass.
- Task 2: the full geometry. Wash (0.06 alpha per interval) and lane strips (6 px, 2 px gaps, 0.6 alpha, catalog group order) in the `drawAxes` hook, flags in a new `draw` hook with newest-first label resolution, 2 px minimum width, clipping to the plot, prune at tmax - 62 s, label and lane fallback without a catalog, the static `FAULT` legend entry and the two offset changes.
- Eight further tests: lanes, flags, minimum width and replace labels, stale freeze and reconnect rebuild, 600 s toggle soak, 18 events in one sample, catalog fallback. `make check` and the whole `make test-ui` suite (96 s) pass.

## Task Commits

1. **Task 1: live and history path for one interval (tracer)** - `0c676a3` (feat)
2. **Task 2: wash, lanes, flags, legend and chrome offsets** - `d44de6e` (feat)

**Plan metadata:** the docs commit that carries this file.

## Files Created/Modified

- `ui/web/js/plot.js` - marks state, `pushFault`, `setFaultCatalog`, `setMarksLoading`, `marksFor`, `faultMarkBoxes`, `markSizes`, `drawLanes` and `drawFlags` hooks, pruning, `loadHistory` rebuild
- `ui/web/js/app.js` - `onFault` and shared hold/replay of fault frames in the join, catalog handed to `setFaultCatalog`, marks hidden from join start to the history reply
- `ui/web/index.html`, `ui/web/app.css` - `FAULT` legend entry, legend top 24 px, timebase bottom 32 px
- `uitest/bench_test.go` - History fills `Faults`, `FaultsAtStart`, `FaultsFrom` from the broker
- `uitest/marks_test.go` - the ten `TestFaultMarks*` tests and their helpers
- `uitest/plot_test.go` - `TestScopeStyle` expects `RPM DUTY TACH FAULT` and checks the swatch

## Decisions Made

See `key-decisions` above. The two that shaped the code: reads go through a pruning, canonically ordered view so reload equality is exact, and marks are hidden between a snapshot and its history reply.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical] Marks hidden between join start and history reply**
- **Found during:** Task 1 (E3 loading truth)
- **Issue:** the plan's loading truth says no marks appear after a reconnect until the history reply, but Phase 4 keeps the old rings on screen, so the old marks would have stayed visible.
- **Fix:** `setMarksLoading(true)` at `startJoin`, cleared by `loadHistory` and `resetScopes`.
- **Files modified:** `ui/web/js/plot.js`, `ui/web/js/app.js`
- **Verification:** `TestFaultMarksHistoryJoin` (nothing drawn while the history is held), `TestFaultMarksEmptyAndStale`
- **Committed in:** `0c676a3`

**2. [Rule 2 - Missing Critical] Test-only export `markSizes`**
- **Found during:** Task 2 (soak test)
- **Issue:** `marksFor` prunes before it copies, so it cannot show whether the stored structures stay flat.
- **Fix:** `markSizes()` returns the stored interval and flag counts without pruning; `TestFaultMarksPruned` checks it mid-run and at the end.
- **Files modified:** `ui/web/js/plot.js`
- **Committed in:** `d44de6e`

---

**Total deviations:** 2 auto-fixed (both Rule 2)
**Impact on plan:** both are small additions needed to make a stated truth testable; no scope change.

## Issues Encountered

- The flood step of `TestFaultMarksReload` first failed because its events started 2 s before the prune bound of the final sample, so about 47 of 1500 flags were legitimately pruned; the test's events were moved inside the window. No page code changed.
- TDD note: the plan marks both tasks `tdd="true"`, but the implementation and its tests were written together and committed per task, so there is no separate RED commit. Each test was run against the implementation and two test expectations were corrected (above and the update-flag centre pixel, which carries the faint wash).

## Known Stubs

None.

## Threat Flags

None. Flag labels are drawn with canvas `fillText` from catalog strings and event kinds; the legend entry is static markup (T-05-28). Mark structures are pruned at 62 s and redrawn at most 20 times a second (T-05-21, `TestFaultMarksPruned`, `TestFaultMarksManyInOneSample`).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- Ready for 05-06 (the parameter menu, wave 5): it can rely on the scope showing the update flag its Apply produces.
- Open human check: view `SIL_UI_SHOTS=DIR make test-ui UI_RUN=TestFaultMarksLanes` and confirm the legend (top 24 px) and timebase (bottom 32 px) offsets against the screenshot; the shot taken here shows them clear of the flags and lanes at 1280 x 720.

## Self-Check: PASSED

- `ui/web/js/plot.js`, `ui/web/js/app.js`, `uitest/marks_test.go` exist; commits `0c676a3` and `d44de6e` are in `git log`.
- `make test-ui UI_RUN='TestFaultMarks|TestScope|TestHistoryJoin|TestPlot|TestRingBounded|TestParity|TestNoCSPViolations|TestLayout'` all PASS; full `make test-ui` PASS; `make check` exit 0; `make test-pkg PKG=./ui/ RUN='TestNoUnsafeDOM|TestJSOpsInOperations'` ok.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
