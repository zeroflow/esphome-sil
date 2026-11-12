# API Coverage — Phase 5 (Fault Injection)

No external API integration: Phase 5 adds fault injection to the plant model, the engine, the supervisor and this project's own control API; no third-party API or new module dependency is added (`go.mod` unchanged).

- Faults are exposed through the project's own control API (`fault.set`, `fault.clear`, `faults` operations; `GET /api/v1/faults`, `POST /api/v1/faults/clear`, fault keys on `GET /api/v1/history`), the `sil fault` CLI and the existing web page, which stays a client of that API.
- The ESPHome native API is consumed only by the existing e2e helpers (`env.APIClient`, `modelSetFan`) as the Home Assistant reaction proxy, with the same per-instance port and key as every other e2e instance. No new capability is used; the per-capability decisions stay as recorded in `../../milestones/v0.1.0-phases/02-full-rev-3-3-bench/COVERAGE.md`.
- Headless Chrome in UI/e2e tests is driven through the in-repo `internal/cdptest` (offline, same-origin), a local test tool, not a runtime API.
