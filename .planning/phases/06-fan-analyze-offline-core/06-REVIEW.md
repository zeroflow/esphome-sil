---
phase: 06-fan-analyze-offline-core
reviewed: 2026-11-13T00:00:00Z
depth: standard
files_reviewed: 57
files_reviewed_list:
  - README.md
  - internal/analyze/compare/calibration_test.go
  - internal/analyze/compare/compare.go
  - internal/analyze/compare/compare_test.go
  - internal/analyze/compare/fitted_calibration_test.go
  - internal/analyze/compare/metrics.go
  - internal/analyze/compare/repeat.go
  - internal/analyze/compare/tolerance.go
  - internal/analyze/compare/tolerance_test.go
  - internal/analyze/estimate/estimate.go
  - internal/analyze/fit/curves.go
  - internal/analyze/fit/fit.go
  - internal/analyze/fit/fit_test.go
  - internal/analyze/fit/identify.go
  - internal/analyze/fit/identify_test.go
  - internal/analyze/fit/optimize.go
  - internal/analyze/fit/recovery_test.go
  - internal/analyze/measure/fakeboard.go
  - internal/analyze/measure/fixtures_test.go
  - internal/analyze/measure/measure.go
  - internal/analyze/measure/measure_test.go
  - internal/analyze/measure/plan.go
  - internal/analyze/measure/plan_test.go
  - internal/analyze/recording/recording.go
  - internal/analyze/recording/recording_test.go
  - internal/analyze/report/report.css
  - internal/analyze/report/report.go
  - internal/analyze/report/report.html.tmpl
  - internal/analyze/report/report.js
  - internal/analyze/report/report_test.go
  - internal/analyze/report/testdata/report-short-plan.toml
  - internal/apperr/codes.go
  - internal/cli/analyze.go
  - internal/cli/analyze_chain_test.go
  - internal/cli/analyze_fit.go
  - internal/cli/analyze_fit_test.go
  - internal/cli/analyze_record_test.go
  - internal/cli/analyze_report.go
  - internal/cli/analyze_report_test.go
  - internal/cli/analyze_test.go
  - internal/cli/analyze_verify_test.go
  - internal/cli/cli.go
  - internal/cli/libguard.go
  - internal/engine/engine.go
  - internal/engine/replay_equivalence_test.go
  - internal/fanlib/fanlib.go
  - internal/fanlib/marshal.go
  - internal/fanlib/marshal_test.go
  - internal/fanlib/v2.go
  - internal/model/fan.go
  - internal/model/plant.go
  - internal/model/plant_pulses_test.go
  - internal/model/pulses_test.go
  - internal/replay/replay.go
  - internal/replay/replay_test.go
  - testdata/fans-v2/analyze-fan2.toml
  - testdata/fans-v2/analyze-noctua.toml
  - uitest/report_test.go
findings:
  critical: 1
  warning: 4
  info: 7
  total: 12
status: issues_found
---

# Phase 6: Code Review Report

**Reviewed:** 2026-11-13
**Depth:** standard
**Files Reviewed:** 57
**Status:** issues_found

## Summary

The offline analysis chain (recording reader and writer, FakeBoard measurement, fit, verify, report, fan-file
writer, library guard) was read in full. `go vet` is clean on the touched packages. Beyond reading, I ran
the chain in a scratch copy of the module outside the repo: simulate, fit and verify on both shipped test fans
at sample periods of 10, 500, 1000 and 2000 ms, and fit, verify and report on degenerate recordings (all
counts 0, constant counts). None of that panicked or misbehaved, so the numeric pipeline holds up well. The
HTML report is correctly contextually escaped. Its JSON block is escaped by `encoding/json`, user strings pass
through `noLinkText`, and the `http(s)://` guard is a real last line of defence.

One real defect: the recording reader, the single trust boundary for machine-written input (T-06-01),
panics on a header line that has no `k` key. The remaining findings are robustness and semantic gaps. They
matter because Phase 7 will feed this reader recordings from a real board and Phase 8 will rely on
pre-registered tolerance files.

## Critical Issues

### CR-01: Recording header line without "k" panics with a nil dereference

**File:** `internal/analyze/recording/recording.go:351`
**Issue:** `addHeader` dereferences `*pr.K` without checking it. `probe.K` is a `*string`, and nothing earlier
in `add` (line 286-291) tests it for nil. Line 1 equal to `{}`, `null` or `{"rec_schema":1}` therefore panics
instead of returning a located `*Error`. I reproduced all three in a scratch copy:
`runtime error: invalid memory address or nil pointer dereference`. `ReadFile` and `Read` are documented to
return `*Error` for every format violation, and `recordingError` in the CLI relies on that to produce the
`recording_invalid` exit-2 JSON error. Instead, `sil fan-analyze verify|fit|report` crash with a Go stack
trace and exit code 2 and no JSON on a one-byte-corrupt file. The body-line path handles this correctly
(`l.K == nil` at line 297), so only line 1 is missed. The tests cover "first line is a cmd" but not "first
line has no k".
**Fix:**
```go
func (p *parser) addHeader(b []byte, pr probe) error {
	if pr.K == nil {
		return errors.New(`line has no "k"`)
	}
	if *pr.K != "hdr" {
		return fmt.Errorf(`first line must be the header (k "hdr"), found k %q`, *pr.K)
	}
	...
```
Add test rows for `{}`, `null` and `{"rec_schema":1}` as line 1.

## Warnings

### WR-01: Output paths are not checked against the command's own inputs

**File:** `internal/cli/analyze.go:73`, `internal/cli/analyze_fit.go:56`, `internal/cli/analyze_report.go:69`
**Issue:** `writeFileAtomic` replaces whatever is at `--out` by rename. None of `simulate`, `fit` or `report`
checks that `--out` differs from the files the command just read. `fit rec.ndjson --out rec.ndjson` destroys
the measurement, which is the only evidence the fitted file's `recording_sha256` points to. `simulate fan.toml
--out fan.toml` replaces the fan file with NDJSON. `fit --base X --out X` does the same to the base. The
library guard (D-09) protects only `fans/` and `SIL_FAN_DIR`. A recording will cost real bench time in Phase
7, so overwriting one by a typo is a data-loss risk.
**Fix:** Before writing, resolve `--out` with the existing `resolvePath` and refuse (`invalid_argument`) when
it equals the resolved path of any input argument (fan, recording, holdout, base, tolerance, plan file):
```go
func refuseInput(out string, inputs ...string) error {
	ro, err := resolvePath(out)
	if err != nil { return nil }
	for _, in := range inputs {
		if in == "" { continue }
		if ri, err := resolvePath(in); err == nil && ri == ro {
			return apperr.Failed("invalid_argument", "--out "+out+" is also an input file", map[string]any{"out": out})
		}
	}
	return nil
}
```

### WR-02: Reader never checks that a cmd line agrees with the plan segment it names

**File:** `internal/analyze/recording/recording.go:388-409` (consumers: `Spans()` at 518-529, fit `curves.go:57`, compare `metrics.go`)
**Issue:** `addCmd` checks only that `seg` is the next index and that `duty` is within 0..1. The role and group
of a span come from `Header.Plan.Segments[c.Seg]` but its duty comes from `Cmd.Duty`, and the two are never
compared. A recording whose header says `ramp_up` at 0.02 while the cmd says 0.9 is accepted, and fit and
verify then score it under the wrong role. The metric names (`steady_up_0.9`), the sweep curves and the
start/stop detection are all built from `Span.Duty`. This is the case Phase 7 can hit if the board command
path quantises or mis-reports a duty, and it would produce a plausible-looking but wrong fit with no error.
Plan dwell is likewise never compared with the observed cmd spacing.
**Fix:** In `addCmd`, require `math.Abs(c.Duty - seg.Duty) <= dutyMatchTol` (for example 0.005, wide enough
for a real board's duty quantisation) and return `fmt.Errorf("cmd duty %g differs from the plan's %g for
segment %d", ...)`. Optionally check that the span length is within a tolerance of `dwell_s` and surface a
mismatch as a warning.

### WR-03: start_latency is judged against the t90 repeatability

**File:** `internal/analyze/compare/metrics.go:322`
**Issue:** `s.add(name, "s", ..., t.FloorS, t.K, s.rep.T90, false)` uses `rep.T90`, the pooled noise of a
measured t90 in seconds, as the repeatability of the start latency. The latency has a separate noise: the time
to the first 3 pulses from rest. `RepeatInfo` has no latency class. The built-in tolerance sets
`StartLatency.K = 0`, so nothing shows today. But `--tolerance FILE` accepts `start_latency.k` up to 100, and
the verdict's `repeatability` field and the report would then describe a limit as `k x repeatability` using
the wrong noise. This is exactly the file that Phase 8 pre-registers before a real-fan run.
**Fix:** Either compute a latency repeatability (the start/stop in the repeat block do not contain a start, so
this is probably not possible) and reject `start_latency.k != 0` in `LoadTolerance` with an explicit message,
or pass `0` here and document that the latency limit is floor-only. Do not reuse `rep.T90`.

### WR-04: verify maps every Verify error to a fan-file error

**File:** `internal/cli/analyze.go:113-116`
**Issue:** `compare.Verify` returns an error for two different causes: the fan has no `[tach]` table, and
"the recording has no segment verify can score". Both become `invalid_argument` with detail `{"fan": c.Fan}`.
For the second cause the fault is the recording, which is a machine-written file and by D-16 should be
infrastructure class 2 (`recording_invalid`). A caller or agent keyed on the code and detail is pointed at the
wrong file and the wrong exit class.
**Fix:** Give `compare` two sentinel errors (`ErrNoTach`, `ErrNothingToScore`) and map them: the first to
`invalid_argument`/`fan`, the second to `recording_invalid` with `file: c.Recording`.

## Info

### IN-01: `decimate` is dead production code

**File:** `internal/analyze/report/report.go:707-718`
**Issue:** `decimate(xs, ys)` is used only by `report_test.go`. `finish` calls `decimateIdx` directly. Tests
therefore exercise a function the product never runs, which is a mild false-confidence risk.
**Fix:** Delete `decimate` and test `decimateIdx` (or `finish`) directly.

### IN-02: The tail-window nominal is copied three times

**File:** `internal/analyze/fit/curves.go:16`, `internal/analyze/compare/metrics.go:21`, `internal/analyze/report/report.go:313`
**Issue:** `estimate` states that it is "the only dwell-tail rule", but the 5 s nominal passed to it is
declared separately in fit, compare and report. If one is changed, fit's curve points, verify's steady metrics
and the report's sweep plot silently read different windows.
**Fix:** Export one `estimate.SteadyTail = 5 * time.Second` and use it in all three.

### IN-03: A raw U+2060 character in the source

**File:** `internal/analyze/report/report.go:150`
**Issue:** `noLinkText` embeds the invisible word joiner literally in the replacement string. It is invisible in
review and editors, easy to strip with a formatter or copy-paste, and it triggered the injection scanner.
**Fix:** `strings.ReplaceAll(s, "://", ":⁠//")`.

### IN-04: Help text of `fan-analyze` is stale

**File:** `internal/cli/cli.go:68`
**Issue:** The command help says "simulate a synthetic recording, verify a fan file against a recording" but the
group now has four verbs, including `fit` and `report`.
**Fix:** "Offline fan analysis: simulate, verify, fit and report on a fan file and a recording."

### IN-05: `Recording.Gaps` can overflow on a hostile file

**File:** `internal/analyze/recording/recording.go:440`
**Issue:** `r.Gaps += int(s.Seq - prev.Seq - 1)` is unbounded: `seq` is any increasing non-negative int64. A
few samples with huge `seq` jumps make `Gaps` wrap negative, and it is printed in the report's inputs table.
The value is display-only, so this is cosmetic, but T-06-01 intends the reader to be hostile-input safe.
**Fix:** Reject a seq jump larger than `maxSamples`, or saturate `Gaps`.

### IN-06: The calibration tests that guard the default tolerance are skipped by default

**File:** `internal/analyze/compare/calibration_test.go:252`, `internal/analyze/compare/fitted_calibration_test.go:274`
**Issue:** Both skip unless `SIL_ANALYZE_SEEDS>=20`. `go test ./...` therefore never checks that
`DefaultTolerance` still passes a correct fit after a later change to fit, replay or the plant. The chain tests
cover a few seeds, but the calibration of the numbers that the README advertises runs only when someone
remembers the variable.
**Fix:** Run it in `make test` or CI with the variable set, or run a small fixed seed count (3 to 5) by default.

### IN-07: `recording.Roles` is an exported mutable slice, and `fit.Run` is a very long function

**File:** `internal/analyze/recording/recording.go:76`, `internal/analyze/fit/fit.go:144-358`
**Issue:** `Roles` is a package-level slice any importer can modify, and `ValidatePlan` reads it. `fit.Run` is
about 215 lines with eight interleaved stages and shared closures (`apply`, `refit`, `tails`) that mutate
`w`, `bestX` and `bestF`. The threshold-pass loop at lines 267-277 has a subtle shape: the third pass applies
`tails()` and its refit and then leaves the loop without a rescan. That is probably intended but is not
documented at the loop.
**Fix:** Make `Roles` unexported with a `ValidRole(string) bool` accessor, and split `Run` along its stages (a
`stage7Tails` method on `problem`, for example) with a comment on the loop's pass accounting.

---

_Reviewed: 2026-11-13_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
