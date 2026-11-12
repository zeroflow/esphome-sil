---
schema_version: 1
open_count: 0
waived_count: 0
fixed_count: 4
total_count: 4
last_updated: 2026-11-12T15:48:43.409Z
---

# Broken Windows Ledger

> Cross-phase defect register. With `workflow.windows_enforce` enabled, `/gsd-ship` blocks while `open_count > 0`.
> Waive with `gsd-tools windows waive <id> "<reason>"` (reason required).
> Mark fixed with `gsd-tools windows fixed <id>`.

| id | phase | kind | file | line | description | status | reason | recorded_at | resolved_at |
|----|-------|------|------|------|-------------|--------|--------|-------------|-------------|
| 1 | 3 | stub | ui/web/index.html |  | readout value elements carry the placeholder -- and the #ports container is empty until 03-02 adds view.js (render and formatters) | fixed |  | 2026-11-09T13:00:55.904Z | 2026-11-09T13:09:04.669Z |
| 2 | 3 | stub | ui/web/index.html |  | empty .scope well per port panel is a placeholder until 03-10 draws the uPlot scope in it | fixed |  | 2026-11-09T13:58:18.589Z | 2026-11-09T14:52:32.656Z |
| 3 | 05 | stub | internal/model/faults.go |  | frozen, no_start, late_start, degraded, tach_dead, wrong_ppr, intermittent and unplugged can be set and listed but have no model effect until plan 05-02 | fixed |  | 2026-11-12T14:27:07.012Z | 2026-11-12T14:38:02.890Z |
| 4 | 05 | stub | ui/web/js/faults.js |  | pressing a lit fault key sends nothing until plan 05-06 opens the parameter menu; the bank's unavailable and no-kinds empty states (.fempty styles exist) get their words from plan 05-10 | fixed |  | 2026-11-12T15:07:50.808Z | 2026-11-12T15:48:43.409Z |

````json
[
  {
    "id": 1,
    "kind": "stub",
    "phase": "3",
    "file": "ui/web/index.html",
    "line": null,
    "description": "readout value elements carry the placeholder -- and the #ports container is empty until 03-02 adds view.js (render and formatters)",
    "status": "fixed",
    "reason": "",
    "recorded_at": "2026-11-09T13:00:55.904Z",
    "resolved_at": "2026-11-09T13:09:04.669Z",
    "milestone": null
  },
  {
    "id": 2,
    "kind": "stub",
    "phase": "3",
    "file": "ui/web/index.html",
    "line": null,
    "description": "empty .scope well per port panel is a placeholder until 03-10 draws the uPlot scope in it",
    "status": "fixed",
    "reason": "",
    "recorded_at": "2026-11-09T13:58:18.589Z",
    "resolved_at": "2026-11-09T14:52:32.656Z",
    "milestone": null
  },
  {
    "id": 3,
    "kind": "stub",
    "phase": "05",
    "file": "internal/model/faults.go",
    "line": null,
    "description": "frozen, no_start, late_start, degraded, tach_dead, wrong_ppr, intermittent and unplugged can be set and listed but have no model effect until plan 05-02",
    "status": "fixed",
    "reason": "",
    "recorded_at": "2026-11-12T14:27:07.012Z",
    "resolved_at": "2026-11-12T14:38:02.890Z",
    "milestone": "v0.2.0"
  },
  {
    "id": 4,
    "kind": "stub",
    "phase": "05",
    "file": "ui/web/js/faults.js",
    "line": null,
    "description": "pressing a lit fault key sends nothing until plan 05-06 opens the parameter menu; the bank's unavailable and no-kinds empty states (.fempty styles exist) get their words from plan 05-10",
    "status": "fixed",
    "reason": "",
    "recorded_at": "2026-11-12T15:07:50.808Z",
    "resolved_at": "2026-11-12T15:48:43.409Z",
    "milestone": "v0.2.0"
  }
]
````
