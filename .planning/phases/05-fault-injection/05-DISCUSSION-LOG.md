# Phase 5: Fault Injection - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-11-12
**Phase:** 05-fault-injection
**Areas discussed:** Stacking and clear rules, Fault semantics and params, CLI and API grammar, Page controls and scope marks

---

## Stacking and clear rules

| Question | Options | Selected |
|----------|---------|----------|
| Several faults per port? | Conflict groups (MECH/TACH/PLUG) · Any combination · One per port | Conflict groups ✓ |
| Conflicting set | Replace with events · Refuse (`fault_conflict`) | Replace ✓ |
| Re-set active kind, new params | Update in place · Clear + set · Refuse | Update in place ✓ |
| Clear semantics | Per kind/all, inactive no-op · inactive error | No-op ✓ |
| Other faults while unplugged | Stay, apply after replug · Unplug clears them | Stay ✓ |

## Fault semantics and params

| Question | Options | Selected |
|----------|---------|----------|
| `stuck` on running fan | Drop to 0 at once · Fast coast | Drop at once ✓ |
| `frozen` tach | Tach keeps noise/quantisation · Bit-exact freeze | Tach keeps noise ✓ |
| degraded/late_start params | Factors on fan's values · Absolute · Single severity | Factors ✓ |
| Intermittent | Per-pulse probability · Dropout windows · Both | Per-pulse ✓ |
| no_start/late_start while running | Keeps running, from next standstill · Force stop | Next standstill ✓ |
| Airflow/power under faults | Follow shaft, stuck = locked-rotor · Pure fan laws | Locked-rotor ✓ |
| Resume after clear | From current shaft state · Always from rest | Current state ✓ |

## CLI and API grammar

| Question | Options | Selected |
|----------|---------|----------|
| Param syntax | Trailing key=value · Repeated --param | key=value ✓ |
| Catalog | `sil fault list` = catalog + active · separate `fault kinds` | Combined ✓ |
| Multi-port | One port per call (clear-all allowed) · Port list/all | One port ✓ |
| Reply | Resulting list + changes · Minimal ack | List + changes ✓ |
| LAN | LAN like set/press · Socket-only mutations | LAN ✓ |

## Page controls and scope marks

| Question | Options | Selected |
|----------|---------|----------|
| Controls layout | Chips + add menu · Toggle row per kind | User asked how a Tektronix scope does it ("digital equivalent of a light-up button") |
| Controls (follow-up) | Backlit keys grouped by conflict group + side menu · Chips + add menu | Backlit keys ✓ |
| Params on page | Small numeric inputs · Defaults only | Numeric inputs ✓ |
| Scope mark | Shaded band · Edge lines · Strip under plot | User asked how Tek would show it; liked the shaded band |
| Scope mark (follow-up) | Band + triangle flags at set/clear · Band only | Band + flags ✓ |
| Reload | History carries fault events · Live only | History ✓ |

**Notes:** The user wants the page in the Tektronix MSO idiom: backlit function keys, bezel groups, side menus, search-mark triangles, shaded gate zones.

## Claude's Discretion

Kind/param names, defaults and ranges; reply/event shape details; key abbreviations, colours, pending feedback, side-menu layout; reuse vs new error code for unknown kind.

## Deferred Ideas

PWM-line-open fault (unverified); time-varying/scheduled faults and profile files (v0.4); multi-port set.
