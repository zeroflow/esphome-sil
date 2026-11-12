---
phase: 05-fault-injection
plan: 06
subsystem: web-ui
tags: [javascript, css, fault-menu, parameter-menu, uitest, headless-chrome]

requires:
  - phase: 05-fault-injection
    provides: "05-05 fault key bank (faults.js, key states, bench fault methods, api.js fault.set / fault.clear rows); 05-10 pending/refused/stale key states and the refusal map pattern; 05-11 scope fault marks (the update flag an Apply produces)"
provides:
  - "faults.js: the parameter menu of a lit key (open/close rules, prefill from ports[i].faults, dirty protection, APPLY PARAMS = fault.set, CLEAR FAULT = fault.clear)"
  - "app.css: div.fmenu, title on the top edge, scrolling body, param rows, softkeys, narrow in-flow layout"
  - "uitest/faults_test.go: eight TestFaultMenu* browser tests and the menu helpers (menuOf, waitMenuOpen, typeParam, ...)"
  - "uitest/parity_test.go: fault.clear in pageOps and a menu Clear in the TestParityRequests session"
affects: [05-12]

actuals:
  tokens: 12400
  tasks: 1
  commits: 1
plan_head_before: 5735c44ea5b08bfabb1fb3f43fd41d80e001a094
plan_head_after: ee2ac5b1c2dba0e4d02fa8d450a7c537a343e4fd

tech-stack:
  added: []
  patterns:
    - "One open menu page-wide held in a module variable; a request that ends after its menu was closed compares its own menu object and does nothing"
    - "Menu closes from paintMenu when the store no longer holds the kind, so only a server report (or the user) closes it; a reply only closes it on success"
    - "Inputs follow inputs.js rules: dirty on input, a dirty or focused input is never overwritten, Enter applies, Escape reverts a dirty input or closes the menu"
    - "Scroll lives on an inner .fmenu-body so the title can sit on the border line without being clipped by the scroll box"

key-files:
  created: []
  modified:
    - ui/web/js/faults.js
    - ui/web/app.css
    - uitest/faults_test.go
    - uitest/parity_test.go

key-decisions:
  - "APPLY PARAMS sends each input as the typed text (A-MENU-TEXT); the page converts and validates nothing, a refusal names what the user wrote"
  - "The 172 px cap and the scroll sit on .fmenu and an inner .fmenu-body (flex column), not on one overflow box, because overflow-y: auto on .fmenu would clip the title that straddles the top border"
  - "Below 640 px the menu is position: relative with its offsets reset (in flow, full width, 4 px under the bank) instead of static, so the absolutely placed title keeps the menu as its containing block"
  - "A server-driven close (kind inactive) returns the focus to the key only when the menu, or the body its disabled control dropped it to, had it; a pointerdown outside or another menu opening never moves the focus"

patterns-established:
  - "Menu test helpers in uitest/faults_test.go: litPage, menuOf, waitMenuOpen/Closed, clickMenuButton, typeParam, paramSel, waitFocusOnKey, keyExpansion, degradedWithFour"

requirements-completed: [FAULT-10]

coverage:
  - id: D1
    description: "Pressing a lit key opens its side menu (title LABEL · PN, role group and label, No parameters and only CLEAR FAULT for a kind without params, focus on CLEAR FAULT, aria-expanded and aria-controls on the key); CLEAR FAULT sends one fault.clear {port, kind} and the key darkens, the menu closes and the focus returns to the key from the server's clear event"
    requirement: FAULT-10
    verification:
      - kind: automated_ui
        ref: "uitest/faults_test.go#TestFaultMenuClear"
        status: pass
      - kind: automated_ui
        ref: "uitest/parity_test.go#TestParityRequests"
        status: pass
    human_judgment: false
  - id: D2
    description: "The DEGR menu shows one row per catalog param (exact name over its range, input pre-filled with the server's value, aria-labels, 96 x 44), typing marks an input dirty, APPLY PARAMS and Enter send one fault.set with every param as typed text, the menu closes on success and reopens with the server's value"
    requirement: FAULT-10
    verification:
      - kind: automated_ui
        ref: "uitest/faults_test.go#TestFaultMenuApply"
        status: pass
    human_judgment: false
  - id: D3
    description: "A refused Apply shows the API message verbatim, outlines every sent input until its own next edit, keeps the menu open with the typed text; a refused Clear shows the message and keeps the menu open; the key stays as the server reports it"
    requirement: FAULT-10
    verification:
      - kind: automated_ui
        ref: "uitest/faults_test.go#TestFaultMenuRefused"
        status: pass
    human_judgment: false
  - id: D4
    description: "A dirty or focused input ignores update events while a clean input takes the server's value; Escape reverts a dirty input and closes the menu from a clean one"
    requirement: FAULT-10
    verification:
      - kind: automated_ui
        ref: "uitest/faults_test.go#TestFaultMenuDirtyProtected"
        status: pass
    human_judgment: false
  - id: D5
    description: "One menu page-wide; it closes on a pointerdown outside it and its key (not inside), on its key pressed again, when another menu opens, on a clear event for its kind, on a fan swap clear, and on Escape with the focus on its key"
    requirement: FAULT-10
    verification:
      - kind: automated_ui
        ref: "uitest/faults_test.go#TestFaultMenuCloseRules"
        status: pass
    human_judgment: false
  - id: D6
    description: "While an Apply or Clear is in flight, and while the link is stale, every menu control is disabled (a second click sends nothing); a menu open when the link drops stays open and works again after the reconnect"
    requirement: FAULT-10
    verification:
      - kind: automated_ui
        ref: "uitest/faults_test.go#TestFaultMenuPendingAndStale"
        status: pass
    human_judgment: false
  - id: D7
    description: "Overflow and long text: a four-param kind scrolls inside a menu of at most 172 px that stays inside its panel below the bank; at 390 px the menu is in flow, full width, under the bank; a 40 character value does not widen the 256 px menu; long names and ranges are ellipsised on one line with the full text in the row title; markup in catalog strings stays text"
    requirement: FAULT-10
    verification:
      - kind: automated_ui
        ref: "uitest/faults_test.go#TestFaultMenuNarrowAndOverflow,TestFaultMenuLongText"
        status: pass
      - kind: unit
        ref: "ui/ui_test.go#TestNoUnsafeDOM,TestJSOpsInOperations"
        status: pass
    human_judgment: false
  - id: D8
    description: "The menu looks like the Tek side menu: violet top edge with the title on the border, grey softkeys, screen-black inputs, no glow"
    verification:
      - kind: screenshot
        ref: "SIL_UI_SHOTS=DIR make test-ui UI_RUN='TestFaultMenuApply|TestFaultMenuNarrow' (fault-menu-degr.png, fault-menu-narrow.png), read during execution"
        status: pass
    human_judgment: true
    rationale: "Aesthetic fit of the menu (colour, spacing, title on the border) is judged by eye; the tests pin geometry and behaviour, not appearance"

duration: 13min
completed: 2026-11-12
status: complete
---

# Phase 5 Plan 6: Fault parameter menu Summary

**Pressing a lit fault key opens the Tek-style side menu: one input per catalog param pre-filled from the server's report, APPLY PARAMS as one in-place `fault.set` with the typed text, CLEAR FAULT as one `fault.clear`, and the key and menu change only from the server's events.**

## Performance

- **Duration:** about 13 min (start time was not captured at run start; estimate from the previous plan's commit at 15:35Z to 15:48Z)
- **Completed:** 2026-11-12T15:48Z
- **Tasks:** 1 (tracer, with the expansion rules in the same task)
- **Files modified:** 4

## Accomplishments

- Tracer: a lit STUCK key opens `div.fmenu` (role group, title `STUCK · P1`, `No parameters`, only CLEAR FAULT with the focus, `aria-expanded` and `aria-controls` on the key); CLEAR FAULT records exactly one `ClearFault {port 1, kind stuck}` and the key, menu and focus follow the server's clear event. `TestParityRequests` now clears a fault from the menu and `fault.clear` is in `pageOps`.
- Apply: `TestFaultMenuApply` pins the rows (`max_rpm` `0.1–1`, `tau` `1–10`, values 0.7 and 2, 96 x 44 inputs, aria-labels), the dirty marker (2 px bottom border), one `SetFault` with `{"max_rpm":"0.5","tau":"2"}` as text, close on success, the reopened menu showing the server's 0.5, and Enter applying too.
- E2 states: refused Apply and Clear, dirty and focused protection, Escape rules, every close rule, pending and stale, overflow, narrow layout and long text each have a browser test. The two screenshots (desktop DEGR menu, 390 px four-param menu with its scrollbar) were read and match the UI-SPEC look.
- `make test-ui` (full browser suite, 84 passing tests, 100 s) and `make check` pass; `TestNoUnsafeDOM` and `TestJSOpsInOperations` pass; `app.css` still declares only 12, 14, 20 and 28 px.

## Task Commits

1. **Task 1: parameter menu of a lit fault key with Apply and Clear (tracer)** - `ee2ac5b` (feat)

**Plan metadata:** the docs commit that carries this file.

The tests were written first and run red (`TestFaultMenuClear` and `TestParityRequests` failed because no menu existed), then the menu was implemented and all eight menu tests passed together. The tracer gate ran in default mode (automated-only verify): the tracer `<verify>` passed end to end before the plan was closed.

## Files Created/Modified

- `ui/web/js/faults.js` - menu state, `openMenu`, `paramRow`, `applyParams`, `clearFault`, `finishRequest`, `paintMenu`, `closeMenu`, document-level pointerdown and Escape rules, `aria-expanded` and `aria-controls` on lit keys
- `ui/web/app.css` - `.fmenu`, `.fmenu-title`, `.fmenu-body`, `.fparam*`, `.fmenu-none`, `.fmenu-keys`, `button.fsoft`, the under-640 px in-flow rule
- `uitest/faults_test.go` - `TestFaultMenuClear`, `Apply`, `Refused`, `DirtyProtected`, `CloseRules`, `PendingAndStale`, `NarrowAndOverflow`, `LongText` and their helpers
- `uitest/parity_test.go` - `fault.clear` in `pageOps`, a menu Clear in the `TestParityRequests` session

## Decisions Made

See `key-decisions` above. The ones that shaped the code: inputs travel as typed text (A-MENU-TEXT, the server validates), and the menu is closed by `paintMenu` when the store no longer holds its kind, so Apply and Clear never change the key or the menu except by closing it after a successful reply.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] `overflow-y: auto` on `.fmenu` would clip its own title**
- **Found during:** Task 1 (CSS design)
- **Issue:** the plan puts `max-height: 172px; overflow-y: auto` on `div.fmenu` and the title on the top border line (`top: -8px`); a scroll box clips children that stick out of its padding box, so the title would be cut off.
- **Fix:** `.fmenu` keeps the 172 px cap and the flex column; an inner `.fmenu-body` (with `min-height: 0`, 4 px padding and -4 px margin so focus rings are not clipped) is the scrolling box. The menu's height is still at most 172 px and a kind with more params scrolls.
- **Files modified:** ui/web/app.css, ui/web/js/faults.js
- **Verification:** `TestFaultMenuNarrowAndOverflow` (four params, height at most 172, body scrolls), screenshots
- **Committed in:** ee2ac5b

**2. [Rule 1 - Bug] `position: static` under 640 px would misplace the title**
- **Found during:** Task 1 (CSS design)
- **Issue:** the plan and UI-SPEC say the narrow menu is `position: static`; the absolutely placed title would then use the bank wrapper as its containing block and land on the wrong line.
- **Fix:** `position: relative; top: auto; right: auto; width: 100%; margin-top: 4px`: still in flow, directly under the bank, full width. `TestFaultMenuNarrowAndOverflow` asserts `relative` (not absolute) instead of `static`.
- **Files modified:** ui/web/app.css, uitest/faults_test.go
- **Committed in:** ee2ac5b

**3. [Rule 2 - Missing critical] `.fmenu[hidden]` rule and a `TestFaultMenuLongText` test**
- **Found during:** Task 1
- **Issue:** `.fmenu { display: flex }` overrides the user-agent `[hidden]` rule, so a closed menu would stay visible; the plan's long-text truth (ellipsis, full text in the row title, ellipsised menu title, markup inert, T-05-19) had no test in its list.
- **Fix:** `.fmenu[hidden] { display: none }`; added `TestFaultMenuLongText`.
- **Files modified:** ui/web/app.css, uitest/faults_test.go
- **Committed in:** ee2ac5b

---

**Total deviations:** 3 auto-fixed (2 bugs, 1 missing critical)
**Impact on plan:** all three are needed for the menu to look and behave as the UI-SPEC describes; no scope creep, no file outside the plan's four.

## Issues Encountered

- A pre-commit-time slip, not a product issue: the first background wait loop used `pgrep -f` with its own command line as the pattern and had to be killed; no test or file was affected.
- No test failed on the first full run after the implementation, so only `TestFaultMenuClear` and `TestParityRequests` have a recorded red phase; the other six menu tests were written together with the implementation and run green.

## Known Stubs

None. The open ledger row `.planning/WINDOWS.md` #4 (pressing a lit key sends nothing until 05-06; empty-state words from 05-10) is now fully delivered and marked fixed.

## Threat Flags

None. Menu title, param names, ranges and values are rendered with `createElement`, `textContent`, the `title` property and `input.value` only (T-05-19: `TestNoUnsafeDOM` passes and `TestFaultMenuLongText` finds no element created from markup in a label). Apply sends the typed text and the server validates it (T-05-20); the only new requests are the existing LAN rows `fault.set` and `fault.clear` (`TestJSOpsInOperations`, `TestParityRequests`); no style attribute was added (`TestNoCSPViolations` passes).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The page now sets, tunes and clears faults through `fault.set` and `fault.clear` only; FAULT-10 is complete on the page side.
- Open human check: view `SIL_UI_SHOTS=DIR make test-ui UI_RUN='TestFaultMenuApply|TestFaultMenuNarrow'` and confirm the menu's look (violet top edge with the title on the border, softkeys, scrollbar in the four-param case).

## Self-Check: PASSED

- Created and modified files exist: `ui/web/js/faults.js`, `ui/web/app.css`, `uitest/faults_test.go`, `uitest/parity_test.go`.
- Commit `ee2ac5b` is in `git log`.
- `make test-ui UI_RUN='TestFaultMenu|TestFaultBank|TestFaultKey|TestFaultMarks|TestParity|TestLayout|TestNoCSPViolations'` is covered by the full `make test-ui` (exit 0, 84 `--- PASS`, one `--- PASS: TestFaultMenuClear`); `make check` exit 0; `make test-pkg PKG=./ui/ RUN='TestNoUnsafeDOM|TestJSOpsInOperations'` ok; `grep -n '"fault.clear"' uitest/parity_test.go` matches the `pageOps` line; `grep -n 'call("fault.clear"' ui/web/js/faults.js` matches.

---
*Phase: 05-fault-injection*
*Completed: 2026-11-12*
