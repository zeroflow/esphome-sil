---
status: testing
phase: 05-fault-injection
source: [05-VERIFICATION.md]
started: 2026-11-12T16:28:17Z
updated: 2026-11-12T16:28:17Z
---

## Current Test

number: 1
name: Scope fault marks look right (wash, lanes, flags, legend, timebase)
expected: |
  Run `SIL_UI_SHOTS=<dir> make test-ui UI_RUN=TestFaultMarksLanes` and view the screenshots. The legend entry for FAULT matches the wash colour, the lane strips sit under the traces, flags sit on the top edge, and the marks line up with the time axis (no visible offset).
awaiting: user response

## Tests

### 1. Scope fault marks look right (wash, lanes, flags, legend, timebase)
expected: Run `SIL_UI_SHOTS=<dir> make test-ui UI_RUN=TestFaultMarksLanes`; FAULT legend matches the wash colour, lane strips sit under the traces, flags on the top edge, marks aligned with the time axis.
result: [pending]

### 2. Fault parameter side menu look and narrow fit
expected: Run `SIL_UI_SHOTS=<dir> make test-ui UI_RUN='TestFaultMenuApply|TestFaultMenuNarrow'` (or press a lit key with parameters on the live page); the side menu (APPLY PARAMS, CLEAR FAULT) looks right, fits at narrow widths and does not clip or overlap the key bank.
result: [pending]

## Summary

total: 2
passed: 0
issues: 0
pending: 2
skipped: 0
blocked: 0

## Gaps
