---
created: 2026-12-06
title: Measuring firmware idles at 0 % outside a measurement
area: analyze/firmware
source: maintainer, during phase 07.1 ("wir ändern später die test-firmware auf 0% = default außerhalb der messung")
---

## Problem

The measuring firmware (`analyze/firmware`, `meter_core.h`) puts every port to 100 % on boot, on API
disconnect (`failsafe("disconnect")`), on `X`, and at the end of the queue (`switch_due`, `E|end`). On the
bench the fan then runs at full speed whenever no `sil fan-analyze run` is connected, which is loud. On
2026-12-06 it was silenced by a temporary holder (`fanoff`, source kept outside the repo in the session scratchpad: a `go run` file under `reports/` trips `internal/lint` `TestNoWallClock`) that stays connected
and keeps queueing 0 % segments.

## Wanted

The default outside a measurement is 0 % (idle, fan off). During a measurement the plan sets the duty.

## Things to decide when doing it

- The 100 % state is requirement **MEAS-02** and Phase 7 decision **D-18** ("all fans to 100 % on boot and when
  the API client disconnects … the board cools nothing, so 100 % is a defined bench state, not thermal
  protection"). Changing it means amending MEAS-02/D-18 to "0 % on boot, disconnect and abort". Since the board
  cools nothing, 0 % is an equally defined bench state, and a quiet one. Decide whether it is 0 % everywhere,
  or configurable (a substitution in the meter YAML, default 0).
- Which triggers change: boot, disconnect, end-of-queue, `X`. An abort mid-run is likely still 0 %.
- Preflight: it currently holds 100 % to check max rpm. That stays; only the idle state changes.
- Recordings start from the preflight's 100 % hold (`measure.EntryDuty`). That does not change, but the
  firmware's idle level and the fake device (`meterfake`) must stay in step, and the offline golden tests of
  the fail-safe must be updated.
- Reflash the bench board by hand (Phase 7 D-03/D-08: manual flashing).

## Done

2026-12-07, OpenSpec change `meter-idle-zero`: boot, disconnect and end of queue idle at 0 %; `X` still holds 100 % so the preflight hands over to segment 0 as before. Not configurable (design decision 1). MEAS-02 amended. Bench board reflashed over the air; the holder loop and `fanoff` are retired.
