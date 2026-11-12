---
phase: 05-fault-injection
plan: 05
subsystem: web-ui
tags: [javascript, es-modules, css, fault-bank, store-fold, uitest, headless-chrome, layout]

requires:
  - phase: 05-fault-injection
    provides: "05-01 fault.set row, ports[n].faults in status and the watch snapshot, the fault event; 05-08 faults catalog row, fault.clear row, control.NewFaultCatalog"
provides:
  - "ui/web/js/faults.js: the per-port fault key bank built from GET /api/v1/faults, lit only from the store, an unlit press sends one fault.set with port and kind"
  - "store.js fault fold (set appends or replaces params, update replaces params, clear removes) and the fault event subscription"
  - "api.js OPS rows faults, fault.set, fault.clear"
  - "app.css: --fault / --fault-face tokens, bank, bezel group, legend, every key state (lit, pending, refused, disabled), empty-bank content classes; loads values at 14 px"
  - "uitest bench: Faults, SetFault, ClearFault with the model's set rules, SetCatalog, MuteFaultEvents, HoldFaults/ReleaseFaults, SetPorts"
  - "layout baselines at 1278 x 1308 and 2560 x 1305 (no scroll, scope >= 128, bank on one row); 1280 x 720 scrolls"
affects: [05-06, 05-10, 05-11]

actuals:
  tokens: 15500
  tasks: 2
  commits: 2
plan_head_before: 6541ffe0dbdabdf33c60e60b87774c71f5077370
plan_head_after: 86ef57e1ebc4f2338ec38e86705a49a693f7e565

tech-stack:
  added: []
  patterns:
    - "Lit state only from the store: a press marks the key pending, the reply ends pending and is otherwise ignored, aria-pressed is set from ports[i].faults alone"
    - "Bank rebuilt only when a JSON signature of (port, catalog) changes (the fillOptions trick); no group or kind name is known to the page"
    - "Bench fault ops reuse model.Faults.Set/Clear/ClearAll, so the fake instance obeys the server's rules without 05-03 or 05-09"

key-files:
  created:
    - ui/web/js/faults.js
    - uitest/faults_test.go
    - .planning/phases/05-fault-injection/deferred-items.md
  modified:
    - ui/web/js/api.js
    - ui/web/js/store.js
    - ui/web/js/app.js
    - ui/web/js/view.js
    - ui/web/index.html
    - ui/web/app.css
    - ui/ui_test.go
    - uitest/bench_test.go
    - uitest/layout_test.go
    - uitest/parity_test.go
    - uitest/hold_test.go

key-decisions:
  - "The body uses min-height: 100vh instead of height: 100vh, so a window shorter than the panels need scrolls instead of letting panels run under the strip (the premise of UI-SPEC 'Vertical budget' that the body already grows was not true of the old CSS)"
  - "The uiOnlyText entry is '.bankwrap, .bankwrap *' (not only '.bankwrap'): the observer matches the element whose text changed, which is the .bank or a key, never the wrapper"
  - "The USR cap test helper scrolls the cap into view, because at 1280 x 720 the strip is now below the fold"
  - "The empty-bank words (FAULT KEYS UNAVAILABLE, NO FAULT KINDS) are left to 05-10; this plan ships only their classes"

patterns-established:
  - "faults.js exports initFaultBank, renderFaults, onCatalog; renderFaults(state, linkState) runs from view.js paint after renderInputs"
  - "Test helpers in uitest/faults_test.go: faultBanks, faultKey, clickFaultKey, waitKeyPressed, waitFaultBanks, selectorOf for 05-06, 05-10 and 05-11"

requirements-completed: [FAULT-10]

coverage:
  - id: D1
    description: "Each port panel has a fault bank built from the catalog (three bezel groups in first-appearance order, nine keys in table order, label text, description title, aria-labels); an unlit key press sends exactly one fault.set {port, kind} and the key lights when the server's fault event arrives"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/faults_test.go#TestFaultBankFromCatalog"
        status: pass
    human_judgment: false
  - id: D2
    description: "A key is lit if and only if its kind is in ports[i].faults: a successful press with the events muted leaves it dark, a fault set from elsewhere lights it, a clear and a replacement darken it, pressing a lit key sends nothing"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/faults_test.go#TestFaultKeyLitOnlyFromServer"
        status: pass
    human_judgment: false
  - id: D3
    description: "Desktop baselines: no vertical scroll, scope >= 128 px and one-row banks (538 px, keys 52 x 44) at 1278 x 1308 and 2560 x 1305; 1280 x 720 scrolls with scopes >= 128; wrap at 1100 px; at 390 px keys >= 44 x 44 with no sideways overflow; only 12, 14, 20, 28 px type"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/layout_test.go#TestLayoutDesktop,TestLayoutPhone,TestLayoutWrap"
        status: pass
    human_judgment: false
  - id: D4
    description: "Parity: every page request is a LAN row (faults and fault.set requested), and the page store equals GET status after a session with fault set, update and clear events"
    requirement: FAULT-10
    verification:
      - kind: browser
        ref: "uitest/parity_test.go#TestParityRequests,TestParityDisplayedValues,TestParityPageState"
        status: pass
      - kind: unit
        ref: "ui/ui_test.go#TestJSOpsInOperations,TestNoUnsafeDOM,TestEmbedContents"
        status: pass
    human_judgment: false
  - id: D5
    description: "The look is the Tek front-panel look: grey softkeys in MECH / TACH / PLUG bezel groups under each fan select, a violet backlit key where a fault is active"
    verification:
      - kind: screenshot
        ref: "SIL_UI_SHOTS=DIR make test-ui UI_RUN=TestLayoutDesktop (layout-1278x1308.png), read during execution"
        status: pass
    human_judgment: true
    rationale: "Visual appearance of the bank (colour, glow, grouping) is judged by eye; the tests pin geometry and state, not aesthetics"

duration: 9min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 5: Fault key bank on the page Summary

**Every port panel now carries the Tektronix-style fault bank: nine backlit keys in MECH / TACH / PLUG bezel groups built from `GET /api/v1/faults`, lit only from `ports[i].faults` (snapshot plus folded `fault` events), an unlit press sending one `fault.set {port, kind}` with server defaults, and the page's layout baselines and parity checks moved to the page with the bank.**

## Performance

- **Duration:** 9 min (14:58Z to 15:08Z)
- **Tasks:** 2 (tracer, expansion)
- **Files modified:** 14 (3 created including deferred-items.md, 11 modified)

## Accomplishments

- Tracer: `TestFaultBankFromCatalog` reads the expected groups, labels, descriptions and aria-labels from `control.NewFaultCatalog()` (nothing hard-coded), presses port 1 STUCK, and sees one `SetFault` call `{"port":1,"kind":"stuck"}`, the key lit and GET status `[stuck]`. `TestFaultKeyLitOnlyFromServer` withholds events and proves a key stays dark after a successful reply, then lights and darkens from events set elsewhere, including a replacement (clear of FROZE plus set of STUCK), and that pressing a lit key records no call.
- `store.js` folds `fault` events so the page store equals GET status exactly after a session with set, update and clear events for port 2 (`TestParityPageState`, faults included).
- Layout: `TestLayoutDesktop` runs the whole Phase 3/4 assertion set at 1278 x 1308 and 2560 x 1305 with the new bank checks (one row of 538 px, keys 52 x 44, bank between the fan row and the loads row, a lit key in every sweep with its glow as the one allowed non-lens effect), and asserts at 1280 x 720 that the page scrolls with every scope >= 128 px. Phone and wrap checks added. Screenshots were read: grey softkeys in bezel groups, violet backlit DEGR and INT keys on port 2.
- Typography fix: the loads values are 14 px; `app.css` declares only 12, 14, 20 and 28 px; the header comment names the lit fault keys as the second light effect.
- `make test-ui` (full browser suite, 71 s) and `make check` (fmt, vet, all Go tests under -race, C++ tests) pass.

## Task Commits

1. **Task 1: fault key bank, lit only from server state (tracer)** - `dd621ad` (feat)
2. **Task 2: key-state styles, layout baselines, 14 px fix and parity (expansion)** - `86ef57e` (feat)

**Plan metadata:** committed with this SUMMARY (docs: complete plan)

The tracer gate ran in default mode (automated-only verify): the tracer `<verify>` passed (the four browser tests and the ui package tests) before expansion started.

## Files Created/Modified

- `ui/web/js/faults.js` - initFaultBank (delegated click), renderFaults (build on signature change, light from the store), onCatalog, press (pending, fault.set, error outline)
- `ui/web/js/store.js`, `api.js`, `app.js`, `view.js`, `index.html` - fault fold, OPS rows, KINDS and loadFaults, paint hook, `div.bankwrap[data-ui-only] > div.bank`
- `ui/web/app.css` - tokens, bank and group, legend, key and every key state, empty-bank classes, 14 px loads, header comment, `body { min-height: 100vh }`
- `uitest/bench_test.go` - fault ops on the model's rules and the five knobs; `uitest/faults_test.go` - the two tests and shared helpers
- `uitest/layout_test.go`, `parity_test.go`, `hold_test.go`, `ui/ui_test.go` - baselines and wrap, parity entries, cap scroll-into-view, embed list

## Decisions Made

- Followed the plan's decisions (D-02, D-17 and the UI-SPEC contract). Lit state comes only from the store; a pending key shows the dashed look and nothing else.
- Fault events are applied by key kind: a `set` of an already listed kind replaces its params in place (the server never sends that, it sends `update`), so the store cannot hold a duplicate.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] The page did not scroll in a window shorter than the panels need, panels ran under the strip**
- **Found during:** Task 2 (the planned "1280 x 720 scrolls" assertion failed: scroll height 720, panels ending at 706 while the strip started at 584)
- **Issue:** `body { height: 100vh }` plus `#ports { min-height: 0 }` made the grid shrink below its rows, so the overflow was hidden under the z-indexed strip and no scrollbar appeared. UI-SPEC "Vertical budget" assumed the body already grew; it did not (the old layout only fitted at 1280 x 720 by a 0 px margin without the bank).
- **Fix:** `body { min-height: 100vh }` (the under-1024 rule already did this); updated the strip comment.
- **Files modified:** ui/web/app.css
- **Verification:** `TestLayoutDesktop/1280x720_scrolls`, the two no-scroll baselines and the full `make test-ui`
- **Committed in:** 86ef57e

**2. [Rule 1 - Bug] The plan's wrap expectation at 1100 px did not match the arithmetic**
- **Found during:** Task 2 (writing the wrap check)
- **Issue:** the plan says TACH sits below MECH at 1100 x 900. The panel's inner width there is 520 px, and MECH + TACH is 286 + 8 + 174 = 468 px, so they share a line and only PLUG wraps. TACH goes below MECH when the inner width is under 468 px (the 390 px phone case, where it does).
- **Fix:** `TestLayoutWrap` asserts MECH and TACH on one line with PLUG wrapped below at 1100 x 900 (the UI-SPEC truth "groups wrap and the page scrolls" holds), and `TestLayoutPhone` asserts TACH and PLUG on a second line below MECH at 390 px.
- **Files modified:** uitest/layout_test.go
- **Committed in:** 86ef57e

**3. [Rule 3 - Blocking] USR hold tests missed the caps after the page started to scroll at 1280 x 720**
- **Found during:** Task 2 (full `make test-ui`: 11 USR tests and TestParityRequests timed out waiting for `button.down`)
- **Issue:** the strip with the caps is below the fold at 1280 x 720, so mouse coordinates from `capCentre` were outside the viewport.
- **Fix:** `capCentre` scrolls the cap into view first.
- **Files modified:** uitest/hold_test.go
- **Committed in:** 86ef57e

**4. [Rule 3 - Blocking] The parity observer's allow-list entry had to match descendants**
- **Found during:** Task 2
- **Issue:** the observer allows an element when it matches an allow-list selector itself, and the element whose text changes is the `.bank` or a key, not `.bankwrap`.
- **Fix:** the entry is `.bankwrap, .bankwrap *`, with the reason from the plan; the count assertion is 5.
- **Files modified:** uitest/parity_test.go
- **Committed in:** 86ef57e

**5. [Rule 2 - Missing critical] TestLayoutPhone's control count and a lit-key exemption in the layout sweep**
- **Found during:** Task 2
- **Issue:** the 390 px control count (10) now includes 36 fault keys; the D-01 sweep forbade every box-shadow outside the lenses although the lit key's glow is the documented second light effect.
- **Fix:** count is `10 + 4 x kinds`; the sweep exempts `.fkey[aria-pressed="true"]` and a lit key is part of every desktop sweep.
- **Files modified:** uitest/layout_test.go
- **Committed in:** 86ef57e

---

**Total deviations:** 5 auto-fixed (2 bugs, 2 blocking, 1 missing critical)
**Impact on plan:** The one production fix is the body min-height; everything else is in tests. No scope creep, no new files beyond the plan's.

## Issues Encountered

- At 1100 px viewport width the page is 1121 px wide because of the fixed-width header cells (older than this phase). Not fixed; recorded in `.planning/phases/05-fault-injection/deferred-items.md`. `TestLayoutWrap` therefore checks that each bank stays inside its panel rather than asserting no sideways overflow.

## Known Stubs

- `ui/web/js/faults.js`: pressing a lit key does nothing (the parameter menu arrives in 05-06), and the bank's empty states (`FAULT KEYS UNAVAILABLE`, `NO FAULT KINDS`) have their classes in `app.css` but no words until 05-10; a failed catalog fetch leaves the bank empty. Both are planned and recorded in `.planning/WINDOWS.md`.

## Threat Flags

None. The page's new requests are the LAN rows `faults` and `fault.set` (checked by `TestJSOpsInOperations` and `TestParityRequests`); catalog strings are rendered with `textContent` and `title` only (`TestNoUnsafeDOM`); all styling is in `app.css` (`TestNoCSPViolations` green).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 05-06 (parameter menu and clear) opens from a lit key (`aria-pressed="true"`, `press` already ignores it) and can use the `fault.clear` OPS row, the `.fmenu` space under `.bankwrap` and the bench's `ClearFault`.
- 05-10 (bank state tests) has the knobs it needs (`SetCatalog`, `MuteFaultEvents`, `HoldFaults`, `SetPorts`, `FailNext("SetFault")`) and every key-state style; it fills `.fempty` in `faults.js`.
- 05-11 (scope marks) owns `app.css` and `bench_test.go` in wave 4; the `fault` events already reach the page (KINDS) and the bench History keeps its sample-only body.
- No new vendored file, no http(s) reference, `go.mod` untouched.

## Self-Check: PASSED

Verified: `ui/web/js/faults.js`, `uitest/faults_test.go`, `ui/web/app.css`, `uitest/bench_test.go` exist; commits `dd621ad` and `86ef57e` exist; `make test-ui` (full) exit 0; `make check` exit 0; `make test-pkg PKG=./ui/` for TestEmbedContents, TestJSOpsInOperations, TestNoUnsafeDOM, TestNoExternalRefs ok; `grep font-size ui/web/app.css` lists only 12, 14, 20 and 28 px; `aria-busy` and `fempty` match in `app.css`; `grep -n 'call("faults")' ui/web/js/app.js` matches; `func (b *bench) SetPorts(` matches one line.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
