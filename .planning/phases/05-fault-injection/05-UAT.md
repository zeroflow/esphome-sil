---
status: complete
phase: 05-fault-injection
source: [05-VERIFICATION.md]
started: 2026-11-12T16:28:17Z
updated: 2026-11-12T19:21:46Z
---

## Current Test

[testing complete]

## Tests

### 1. Scope fault marks look right (wash, lanes, flags, legend, timebase)
expected: Run `SIL_UI_SHOTS=<dir> make test-ui UI_RUN=TestFaultMarksLanes`; FAULT legend matches the wash colour, lane strips sit under the traces, flags on the top edge, marks aligned with the time axis.
result: pass

### 2. Fault parameter side menu look and narrow fit
expected: Run `SIL_UI_SHOTS=<dir> make test-ui UI_RUN='TestFaultMenuApply|TestFaultMenuNarrow'` (or press a lit key with parameters on the live page); the side menu (APPLY PARAMS, CLEAR FAULT) looks right, fits at narrow widths and does not clip or overlap the key bank.
result: pass

## Summary

total: 2
passed: 2
issues: 0
pending: 0
skipped: 0
blocked: 0

## Gaps
