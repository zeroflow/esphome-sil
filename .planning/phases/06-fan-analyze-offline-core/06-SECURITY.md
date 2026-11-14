---
phase: "06"
slug: "fan-analyze-offline-core"
status: verified
# threats_open = count of OPEN threats at or above workflow.security_block_on severity (the blocking gate)
threats_open: 0
asvs_level: 1
created: "2026-11-14"
---

# Phase 06 — Security

> Per-phase security contract: threat register, accepted risks, and audit trail.

---

## Trust Boundaries

| Boundary | Description | Data Crossing |
|----------|-------------|---------------|
| Recording file → `recording.Read` | NDJSON recordings and plan TOML files are user- or agent-supplied and may be malformed or hostile | Recording lines, header strings, plan numbers (no secrets) |
| Tolerance / fan TOML → strict loaders | Tolerance files and `fan.toml` decide verdicts; a loosened file must be visible | Floors, k, thresholds (no secrets) |
| CLI `--out` → filesystem | `simulate`, `fit`, `report` write files; must not clobber inputs or the shipped `fans/` library | Generated recordings, fan files, report.html |
| report.html → browser | File-derived strings and inlined uPlot rendered in a browser offline | Fan names, source texts, plot data |
| Go module graph | Supply chain of the binary | Dependencies (none added) |

---

## Threat Register

| Threat ID | Category | Component | Severity | Disposition | Mitigation | Status |
|-----------|----------|-----------|----------|-------------|------------|--------|
| T-06-01 | Denial of service | recording Read | medium | mitigate | 1 MiB line cap, 64 MiB file cap (`recording.go`, `TestReadCaps`) | closed |
| T-06-02 | Tampering | `writeFileAtomic` | medium | mitigate | `os.CreateTemp` + rename (`internal/cli/analyze.go:237`), directory `--out` refused | closed |
| T-06-03 | Information disclosure | recording header | low | mitigate | fixed header fields only (board "fake", "synthetic"); asserted in `fit_test.go` | closed |
| T-06-04 | Denial of service | recording Read, LoadPlanFile | medium | mitigate | caps in fixed order incl. `maxSamples = 800_000` (`recording.go:43`), plan 64 KiB | closed |
| T-06-05 | Tampering | plan and recording numbers | medium | mitigate | NaN/range checks (`recording.go:411`) | closed |
| T-06-06 | Tampering | header and plan strings | low | mitigate | `unicode.IsControl` refusal (`recording.go:520`), lengths capped | closed |
| T-06-20 | Tampering | plan timing vs Board | low | mitigate | shared `ValidateSamplePeriod` / `ValidatePlan` (`recording.go:594`) | closed |
| T-06-07 | Tampering | engine cadence constants | low | accept | aliases keep engine values; `TestReplayMatchesEngine` catches drift | closed (accepted) |
| T-06-08 | Tampering | `fanlib.Marshal` | medium | mitigate | `hasControl` refusal, escaping, output re-parsed by `Parse` (`marshal.go:38,77,122`) | closed |
| T-06-09 | Denial of service | fit optimiser | low | mitigate | `evalBudget = 400`, bounded box (`fit/fit.go:115`) | closed |
| T-06-10 | Tampering | `checkLibraryPath` (D-09) | high | mitigate | symlink-resolved containment; `TestLibraryGuard` (`analyze_fit_test.go:232`); UAT/verification confirmed `library_write_refused` | closed |
| T-06-11 | Tampering | tolerance file | medium | mitigate | `DisallowUnknownFields` (`tolerance.go:125`), required keys, sha256 + provisional in verdict | closed |
| T-06-12 | Repudiation | in-sample verdict | medium | mitigate | `Verdict.Holdout` + stderr note; `TestHoldoutFlag` | closed |
| T-06-21 | Repudiation | D-31 relaxed limit | medium | mitigate | threshold_margin-bounded, printed `near_threshold`; `TestThresholdAdjacentPointsScored`, `TestMutantsFail` | closed |
| T-06-13 | Repudiation | fit provenance | medium | mitigate | flat params rewritten unobservable; `TestFitFlatParameterIsUnobservable` | closed |
| T-06-14 | Denial of service | stop-duty profile | low | mitigate | `profileWindow`, `profileEvals = 200` (`fit/fit.go:136`) | closed |
| T-06-15 | Tampering | report.html XSS | medium | mitigate | `html/template` (`report.go:20`), JSON data block, textContent; `TestReportEscapes` | closed |
| T-06-16 | Information disclosure | report.html contents | medium | mitigate | base names + sha256 only; `TestReportDeterministic` | closed |
| T-06-17 | Denial of service | plot data size | low | mitigate | min/max decimation; `TestReportDecimatesLongPlots` | closed |
| T-06-18 | Tampering | inlined uPlot | low | mitigate | refuses `http` / `</script` in vendored JS (`report.go:188`); hash-pinned vendor files | closed |
| T-06-19 | Tampering | DefaultTolerance tuning | medium | mitigate | calibration tests (`TestMutantsFail`), provisional label | closed |
| T-06-22 | Denial of service | `recording.addHeader` | high | mitigate | nil-K check, `line has no "k"` refusal (`recording.go:299`); reproduced in 06-VERIFICATION | closed |
| T-06-23 | Tampering | `recording.addCmd` | medium | mitigate | `cmdDutyTol` check against plan segment (`recording.go:206`) | closed |
| T-06-24 | Repudiation | fit stages 6 and 8 | high | mitigate | `FlatDelta` gate fixed (`curves.go:257`), whole-recording profile; per-seed `checkFlatNotMeasured` | closed |
| T-06-25 | Denial of service | extra profile refits | low | mitigate | at most two candidates × `profileEvals` | closed |
| T-06-26 | Repudiation | start_latency limit | medium | mitigate | repeatability 0, k must be 0; `TestStartLatencyFloorOnly` | closed |
| T-06-27 | Spoofing | verify/report error attribution | low | mitigate | sentinel errors + `errors.Is` (`analyze_report.go:74`) | closed |
| T-06-28 | Repudiation | report unobservable text | low | mitigate | fit-marked sentence in `report.html.tmpl:67` | closed |
| T-06-29 | Tampering | `--out` of simulate, fit, report | high | mitigate | `os.SameFile` against every input (`libguard.go:118`), `input_write_refused` | closed |
| T-06-30 | Tampering | check-to-rename window | low | accept | local single-user tool; see Accepted Risks | closed (accepted) |
| T-06-31 | Repudiation | REQUIREMENTS.md / review disposition | medium | mitigate | each fixed row names plan and commits (`06-REVIEW-DISPOSITION.md:64`) | closed |
| T-06-SC | Tampering | Go module installs | high | mitigate | no new dependency: `go.mod`/`go.sum` last touched in phase 03 (`e847058`), unchanged across phase 06 | closed |

*Status: open · closed · open — below high threshold (non-blocking)*
*Severity: critical > high > medium > low — only open threats at or above workflow.security_block_on count toward threats_open*
*Disposition: mitigate (implementation required) · accept (documented risk) · transfer (third-party)*

---

## Accepted Risks Log

| Risk ID | Threat Ref | Rationale | Accepted By | Date |
|---------|------------|-----------|-------------|------|
| AR-06-01 | T-06-07 | Cadence aliases keep the engine's values; every engine test and `TestReplayMatchesEngine` fail on drift | 06-03-PLAN threat model | 2026-11-12 |
| AR-06-02 | T-06-30 | Local single-user tool; the TOCTOU window is the command's own run, and anyone able to swap files in the user's directory can already overwrite them | 06-12-PLAN threat model | 2026-11-13 |

*Accepted risks do not resurface in future audit runs.*

---

## Security Audit Trail

| Audit Date | Threats Total | Closed | Open | Run By |
|------------|---------------|--------|------|--------|
| 2026-11-14 | 32 | 32 | 0 | gsd-secure-phase orchestrator (L1 grep-depth, auditor skipped per short-circuit: plan-time register, ASVS 1, threats_open 0) |

---

## Sign-Off

- [x] All threats have a disposition (mitigate / accept / transfer)
- [x] Accepted risks documented in Accepted Risks Log
- [x] `threats_open: 0` confirmed
- [x] `status: verified` set in frontmatter

**Approval:** verified 2026-11-14
