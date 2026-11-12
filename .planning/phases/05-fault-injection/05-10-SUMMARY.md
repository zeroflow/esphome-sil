---
phase: 05-fault-injection
plan: 10
subsystem: web-ui
tags: [javascript, fault-bank, e1-states, uitest, headless-chrome]

requires:
  - phase: 05-fault-injection
    provides: "05-05 fault key bank (faults.js, app.css key-state and .fempty rules, bench knobs SetCatalog, MuteFaultEvents, HoldFaults, SetPorts)"
provides:
  - "faults.js: the bank words FAULT KEYS UNAVAILABLE (failed catalog fetch) and NO FAULT KINDS (zero kinds), an empty 64 px bank before the first catalog answer"
  - "faults.js: the refusal outline keyed by port and kind, so a rebuild of the keys neither drops nor moves it"
  - "uitest/faults_test.go: a browser test of every E1 state of the UI-SPEC (refused, pending, press racing an event, catalog states, stale, zero-one-many, long label, wrapping group)"
affects: [05-06, 05-11]

actuals:
  tokens: 11000
  tasks: 2
  commits: 2
plan_head_before: 6d3b76f1784bf7a6b4015fada15bff40478c8062
plan_head_after: b22b179a8d13a4e3b7c5a982f3160953300a5e93

tech-stack:
  added: []
  patterns:
    - "Bank signature covers the empty states too (not answered, unavailable, no kinds), so a bank is rebuilt only when what it shows changes"
    - "Per-key state (pending, refused) lives in module maps keyed port:kind and is applied by paintKey, never held on an element"
    - "Two-tab tests install a timer-based requestAnimationFrame in each tab, because Chrome runs no animation frames in the hidden one and the page paints from rAF"

key-files:
  created: []
  modified:
    - ui/web/js/faults.js
    - uitest/faults_test.go

key-decisions:
  - "The refusal timer is keyed port:kind like pending and applied in paintKey, instead of a class set once on the pressed element"
  - "catalogFailed separates 'not answered yet' (empty bank) from 'fetch failed' (words), both being catalog === null"

requirements-completed: [FAULT-10]

coverage:
  - id: D1
    description: "A refused fault.set shows the API message verbatim and a 2 px red outline on the key for 5 s (a second refusal restarts the timer, the outline survives a rebuild of the keys); the key stays unlit"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/faults_test.go#TestFaultKeyRefused,TestFaultKeyRefusalSurvivesRebuild"
        status: pass
    human_judgment: false
  - id: D2
    description: "A pending key is aria-busy, disabled, dashed at opacity 0.7 and unlit; a second press sends nothing; a server event during the request wins; two pages show the same lit keys at every step"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/faults_test.go#TestFaultKeyPending,TestFaultKeyPressRacesEvent"
        status: pass
    human_judgment: false
  - id: D3
    description: "Bank content without keys: empty 64 px bank before the catalog answers, FAULT KEYS UNAVAILABLE with its body and the server text in the message line after a failed fetch, NO FAULT KINDS for zero kinds, keys back on the next reconnect"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/faults_test.go#TestFaultBankCatalogStates"
        status: pass
    human_judgment: false
  - id: D4
    description: "Keys disabled at 0.4 with the last lit state kept while the WebSocket is lost, re-derived from the fresh snapshot after the reconnect; nothing lit and no key enabled while CONNECTING"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/faults_test.go#TestFaultKeysDisabledWhileStale"
        status: pass
    human_judgment: false
  - id: D5
    description: "One bank per ports entry, zero to three lit keys per port, long labels truncated in the 52 px key with markup in a description inert, groups wrapping inside the bank"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/faults_test.go#TestFaultBankZeroOneMany,TestFaultKeyLongLabel,TestFaultGroupWraps"
        status: pass
    human_judgment: false

duration: 7min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 10: Fault bank E1 states Summary

**The fault bank now shows every E1 state of the UI-SPEC and lights or darkens a key only from server data in all of them: the words for a failed or empty catalog, a per-key refusal outline that survives a rebuild, and a browser test for each state.**

## Performance

- **Duration:** 7 min (15:16Z to 15:23Z)
- **Tasks:** 2 (tracer, expansion)
- **Files modified:** 2 (`ui/web/js/faults.js`, `uitest/faults_test.go`)

## Accomplishments

- Tracer: a refused press shows the server's text verbatim (markup stays literal) and the 2 px solid red outline for 5 s; a second refusal restarts the timer; a pending key is busy, disabled, dashed at 0.7 and a second press records no second `SetFault`; a press racing a server event never lights a key the server did not report (FROZE lights, STUCK waits for the replace, a second page agrees at every step).
- `faults.js` keeps refusals in a `port:kind` map applied by `paintKey`, like `pending`. The new `TestFaultKeyRefusalSurvivesRebuild` failed against the 05-05 code (outline lost when a changed catalog rebuilt the keys) and passes now.
- Catalog states: `onCatalog(null)` now means "failed" (`catalogFailed`), distinct from "not answered yet". The bank signature covers `""`, `unavailable` and `no-kinds`, so a bank is rebuilt only when what it shows changes. Words are built with `createElement` and `textContent`.
- Stale and zero-one-many, long label, wrapping group: pinned with browser tests (behaviour 05-05's `paintKey` and CSS already delivered, so those tests passed on first run).
- `make test-ui` for `TestFault|TestNoCSPViolations|TestFanSelect|TestErrorLine` (15 tests) and `make check` pass; `TestNoUnsafeDOM`, `TestJSOpsInOperations`, `TestNoExternalRefs` pass.

## Task Commits

1. **Task 1: refused and pending fault keys keep the server's state (tracer)** - `cde7f1b` (feat)
2. **Task 2: bank words for a failed or empty catalog and E1 state tests (expansion)** - `b22b179` (feat)

The tracer gate ran in default mode (automated-only verify): the tracer verify passed end to end before expansion started.

## Files Created/Modified

- `ui/web/js/faults.js` - refusal map and `flagError(port, kind)`, `catalogFailed`, `UNAVAILABLE` and `NO_KINDS` words, `buildEmpty`, signature covering the empty states
- `uitest/faults_test.go` - eleven tests and helpers (`keyLookOf`, `litKinds`, `livePage`, `bankStates`, `waitBankHead`, `wantEmptyBanks`)

## Decisions Made

- The refusal outline is state, not an element class: it is keyed `port:kind` and applied on every paint, so it cannot be lost to a rebuild or land on another port's key.
- `catalog === null` is split by `catalogFailed` so the "empty before the first answer" and "unavailable" states differ without a second variable on the bank element.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] The two-page concurrency test needed animation frames in the hidden tab**
- **Found during:** Task 1 (`TestFaultKeyPressRacesEvent`)
- **Issue:** the page paints from `requestAnimationFrame` (`view.js render`); the tab opened first is hidden once a second tab opens and Chrome runs no frames there, so the first page's store held FROZE while its key stayed dark.
- **Fix:** the test replaces `window.requestAnimationFrame` in both tabs with a 16 ms timer; the page code is unchanged. No product bug: a hidden tab catches up when shown.
- **Files modified:** uitest/faults_test.go
- **Committed in:** cde7f1b

**2. [Rule 1 - Bug] Refusal outline lost when the keys were rebuilt**
- **Found during:** Task 1 (hardening the plan's "per key, restarts its timer")
- **Issue:** 05-05 set the class on the pressed element and cleared it with a timer holding that element; a catalog change inside the 5 s replaced the element and dropped the outline.
- **Fix:** refusals are kept in a `port:kind` map and applied by `paintKey`.
- **Files modified:** ui/web/js/faults.js, uitest/faults_test.go (`TestFaultKeyRefusalSurvivesRebuild`, not in the plan's test list)
- **Committed in:** cde7f1b

**3. [Rule 1 - Plan arithmetic] Eight kinds do not wrap at 1280 px**
- **Found during:** Task 2 (`TestFaultGroupWraps`)
- **Issue:** eight keys need 454 px, the 1280 px panel gives 610, so the plan's eight-kind case never wraps on a desktop.
- **Fix:** the test runs eight kinds at 390 px (phone, 356 px panel) and fourteen kinds at 1280 px; both assert two or more lines, every key inside its group, group inside its bank, group taller than 64.
- **Files modified:** uitest/faults_test.go
- **Committed in:** b22b179

**4. [Rule 1 - Plan wording] Stale test holds the snapshot instead of `FailWatchAfterSnapshot`**
- **Found during:** Task 2
- **Issue:** `FailWatchAfterSnapshot` sends a snapshot first, so the page would flap live-stale-live; the stale look needs a held reconnect.
- **Fix:** `HoldSnapshot` plus `DropStreams` (the `TestStaleAndReconnect` pattern), with the server's state changed during the hold to prove the page shows only its last report.
- **Files modified:** uitest/faults_test.go
- **Committed in:** b22b179

---

**Total deviations:** 4 auto-fixed (2 bugs, 1 blocking, 1 plan arithmetic)
**Impact on plan:** one production fix (refusal map) and the empty-state words; everything else is tests. No scope creep, no file outside the plan's two plus this SUMMARY. No missing CSS rule (`.fempty*`, `.fkey[aria-busy]`, `.fkey.error`, `:disabled` all existed from 05-05).

## Issues Encountered

- Five of the plan's tests (`TestFaultKeyPending`, `TestFaultKeyPressRacesEvent`, `TestFaultKeysDisabledWhileStale`, `TestFaultBankZeroOneMany`, `TestFaultKeyLongLabel`, `TestFaultGroupWraps` apart from the empty-state ones) passed against the 05-05 code on first run: 05-05 had already built the pending, stale, long-label and wrap behaviour in `faults.js` and `app.css`. They now pin it. RED was shown for `TestFaultBankCatalogStates` and `TestFaultKeyRefusalSurvivesRebuild`.

## Known Stubs

None added. The ledger row `.planning/WINDOWS.md` #4 (open) still names the empty-state words as owed by 05-10; they are delivered here, and its other half (pressing a lit key opens the parameter menu) stays for 05-06.

## Threat Flags

None. Catalog strings, descriptions and error messages are rendered with `textContent`/`title` only (T-05-29): `TestFaultKeyLongLabel` finds no `b`, `img` or `script` element created from a description with markup and no console error from an injected handler, and `TestNoUnsafeDOM` passes. No new request, endpoint or style attribute.

## User Setup Required

None.

## Next Phase Readiness

- 05-06 (parameter menu) opens from a lit key; the key states it relies on (pending, refused, disabled, lit) are now pinned, and `faults.js` `refused`/`pending` maps are the pattern for per-control state.
- 05-11 (scope marks) is unaffected: this plan touched only `faults.js` and `faults_test.go`.

## Self-Check: PASSED

Verified: `ui/web/js/faults.js` and `uitest/faults_test.go` exist; commits `cde7f1b` and `b22b179` exist; `make test-ui UI_RUN='TestFault|TestNoCSPViolations|TestFanSelect|TestErrorLine'` exit 0 (15 `--- PASS`); `make check` exit 0; `grep -n 'FAULT KEYS UNAVAILABLE' ui/web/js/faults.js` and `grep -n 'NO FAULT KINDS' ui/web/js/faults.js` match; `make test-pkg PKG=./ui/` for `TestNoUnsafeDOM`, `TestJSOpsInOperations`, `TestNoExternalRefs` ok.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
