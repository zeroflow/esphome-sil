---
phase: "05"
slug: "fault-injection"
status: secured
# threats_open = count of OPEN threats at or above workflow.security_block_on severity (the blocking gate)
threats_open: 0
asvs_level: 1
block_on: high
created: "2026-11-12"
audited_at: f539817
---

# Phase 05 — Security

> Per-phase security contract: threat register, accepted risks, and audit trail.

---

## Trust Boundaries

| Boundary | Description | Data Crossing |
|----------|-------------|---------------|
| LAN client → control API | `fault.set` and `fault.clear` POSTs and the `faults` GET on the unauthenticated LAN listener (Phase 3 D-08), behind the existing `web.Guard` | JSON bodies (port, kind, params), capped at 64 KiB, unknown fields refused |
| CLI / socket → supervisor | `sil fault set/clear/list` over the instance socket | Same rows and parsers as the LAN path |
| Engine → events / history | Fault events (set, update, clear with reason) fan out to watch/WS clients and the broker's fault history | Fault kind, params map, reason; retention bounded by time and `FaultHistoryMax` |
| Control API → LAN page | Fault catalog (labels, descriptions, groups, param ranges) and active faults rendered by `faults.js` and drawn by `plot.js` | Catalog strings and numbers; rendered with `textContent` / canvas `fillText` only |

No new listener, endpoint family, auth path, dependency or third-party API is added in this phase (see COVERAGE.md).

---

## Threat Register

| Threat ID | Category | Component | Severity | Disposition | Mitigation | Status |
|-----------|----------|-----------|----------|-------------|------------|--------|
| T-05-01 | Tampering | fault.set row | high | mitigate | POST behind existing `web.Guard`; `TestCSRFCoversEveryMutatingRoute` (internal/web/guard_test.go) iterates `control.Operations` | closed |
| T-05-02 | Tampering / DoS | parseFaultSet, opFaultSet | high | mitigate | `io.LimitReader(r.Body, 1<<16)` + `DisallowUnknownFields` (internal/control/operations.go:163-170); finite/range/whole checks; `unknown_fault` (internal/supervisor/faults.go:94) | closed |
| T-05-03 | Spoofing / Elevation | LAN fault control | low | accept | AR-05-01 | closed |
| T-05-04 | Tampering (data race) | fault params maps in events and snapshots | medium | mitigate | Copy-on-set/clear, deep copies in `Plant.Faults`/`build()`; unit suites green under `-race` | closed |
| T-05-05 | Tampering (record/engine desync) | applyChange extraction | high | mitigate | Separate no-behaviour-change commit; fault ops record nothing (D-20), set in restart gap refused (D-21); supervisor suite green under `-race` | closed |
| T-05-06 | DoS / Tampering | effectiveParams, tachScale | medium | mitigate | Only range-checked params reach the model; start duty clamped at 1; degraded scales by a positive factor | closed |
| T-05-07 | DoS | stepTach per-pulse loop | low | accept | AR-05-02 | closed |
| T-05-08 | DoS | opFaultSet / opFaultClear bodies | medium | mitigate | 64 KiB cap + unknown fields refused; `TestFaultHandlers` (internal/control/control_test.go) | closed |
| T-05-09 | Tampering | parseFaultSet | high | mitigate | `TestSetFaultValidation`, `TestSetFaultBoundaries` (internal/supervisor/faults_test.go) | closed |
| T-05-10 | Information disclosure | error detail echoes | low | accept | AR-05-03 | closed |
| T-05-11 | Tampering (race) | fault ops vs Set/SimRestart | high | mitigate | `TestFaultRaceWithSetAndSimRestart` (internal/supervisor/faults_test.go) under `-race` | closed |
| T-05-12 | DoS (memory) | broker fault history | medium | mitigate | 300 s retention + per-(port, kind) fold + `FaultHistoryMax = 1<<15` valve (internal/events/events.go:50); `TestFaultHistoryCap`, `TestEngineFaultHistoryFullRefusesSet` | closed |
| T-05-13 | DoS (event flood) | rapid fault toggles | low | mitigate | Valve refuses sets instead of growing; bounded subscriber queues report lagged | closed |
| T-05-14 | Repudiation | lifecycle clears | medium | mitigate | Clears are events with reason `fan_swap` / `engine_stopped` (internal/events/events.go:104, internal/engine/engine.go:84) | closed |
| T-05-15 | Tampering (data race) | snapshots carrying faults | medium | mitigate | `TestEngineFaultSnapshotsDoNotShare` (internal/engine/faults_test.go) under `-race` | closed |
| T-05-16 | Tampering (XSS) | faults.js catalog rendering | high | mitigate | `createElement` + `textContent`; no `innerHTML`/`insertAdjacentHTML`/`outerHTML` in ui/web/js; `TestNoUnsafeDOM` (ui/ui_test.go) | closed |
| T-05-17 | Tampering (CSP bypass) | bank styling | medium | mitigate | Styles via app.css only; `TestNoCSPViolations` (uitest/plot_test.go) | closed |
| T-05-18 | Elevation | page calling non-LAN rows | medium | mitigate | `TestJSOpsInOperations` (ui/ui_test.go), `TestParityRequests` (uitest/parity_test.go) | closed |
| T-05-19 | Tampering (XSS) | menu title, param names, ranges | high | mitigate | `TestNoUnsafeDOM`, `TestFaultMenuLongText` (uitest/faults_test.go) | closed |
| T-05-20 | Tampering | menu inputs → fault.set | medium | mitigate | Page sends text; server validates (T-05-02/T-05-09); CSRF guard unchanged | closed |
| T-05-21 | DoS (client) | plot.js mark structures | low | mitigate | Prune at tmax − 62 s, ≤ 1 redraw per frame; `TestFaultMarksPruned`, `TestFaultMarksManyInOneSample` (uitest/marks_test.go) | closed |
| T-05-22 | Information disclosure / Tampering | e2e instances' web listener | low | mitigate | Harness narrows to `127.0.0.1` (e2e/web_test.go:139) | closed |
| T-05-23 | Repudiation | README accuracy | low | accept | AR-05-04 | closed |
| T-05-24 | Tampering | fault.clear row, faults row | high | mitigate | POST behind `web.Guard`, GET on reviewed read-only list; `TestCSRFCoversEveryMutatingRoute` | closed |
| T-05-25 | Tampering / DoS | opFaultClear, parseFaultClear | medium | mitigate | 64 KiB cap, unknown fields refused, port range and `unknown_fault` checks, clear-all bounded by port count | closed |
| T-05-26 | Repudiation / Tampering | HistoryWithFaults | medium | mitigate | `TestFaultHistoryExact` (internal/events/events_test.go) against a brute-force oracle | closed |
| T-05-27 | DoS (self-denial) | fault_history_full refusal | low | accept | AR-05-05 | closed |
| T-05-28 | Tampering (XSS) | flag labels | medium | mitigate | Canvas `fillText` (ui/web/js/plot.js:430), static legend markup; `TestNoUnsafeDOM` | closed |
| T-05-29 | Tampering (XSS) | faults.js empty-state, long-label, error rendering | high | mitigate | `TestFaultKeyLongLabel` (uitest/faults_test.go), `TestNoUnsafeDOM` | closed |
| T-05-SC | Tampering | npm/pip/cargo/go module installs | low | accept | AR-05-06 | closed |

*Status: open · closed · open — below high threshold (non-blocking)*
*Severity: critical > high > medium > low — only open threats at or above workflow.security_block_on count toward threats_open*
*Disposition: mitigate (implementation required) · accept (documented risk) · transfer (third-party)*

---

## Accepted Risks Log

| Risk ID | Threat Ref | Rationale | Accepted By | Date |
|---------|------------|-----------|-------------|------|
| AR-05-01 | T-05-03 (low) | Same residual as `set` and `press` (Phase 3 D-18/D-19): the LAN API is unauthenticated on purpose, `--listen 127.0.0.1` keeps it local, a fault changes only a simulator; lifecycle rows stay socket-only | plan (05-01 threat model) | 2026-11-12 |
| AR-05-02 | T-05-07 (low) | One loop iteration per whole pulse; at 16 ppr and a few thousand rpm that is under 2000 hash calls per sim second per port | plan (05-02 threat model) | 2026-11-12 |
| AR-05-03 | T-05-10 (low) | Error details echo only the caller's own input and the public catalog bounds; no paths, keys or internals | plan (05-03 threat model) | 2026-11-12 |
| AR-05-04 | T-05-23 (low) | README describes behaviour pinned by this phase's e2e and unit tests; drift is caught by review | plan (05-07 threat model) | 2026-11-12 |
| AR-05-05 | T-05-27 (low) | Only a set flooder is refused, only for new sets/updates, only until its events age past 300 s sim time; clears always pass so teardown never fails | plan (05-09 threat model) | 2026-11-12 |
| AR-05-06 | T-05-SC (low) | No package installed, upgraded or vendored; go.mod, go.sum and ui/web/vendor unchanged across the phase; `TestVendorHashes` green; `make test-contract` keeps `lock-check` | plan (all 05 threat models) | 2026-11-12 |

*Accepted risks do not resurface in future audit runs.*

---

## Security Audit Trail

| Audit Date | Threats Total | Closed | Open | Run By |
|------------|---------------|--------|------|--------|
| 2026-11-12 | 30 | 30 | 0 | /gsd-secure-phase orchestrator, L1 grep-depth short-circuit (register authored at plan time, ASVS L1, block_on high) at f539817; `go test -race ./internal/... ./ui/` and the fault UI security tests re-run green |

---

## Sign-Off

- [x] All threats have a disposition (mitigate / accept / transfer)
- [x] Accepted risks documented in Accepted Risks Log
- [x] `threats_open: 0` confirmed
- [x] `status: secured` set in frontmatter

**Approval:** verified 2026-11-12
