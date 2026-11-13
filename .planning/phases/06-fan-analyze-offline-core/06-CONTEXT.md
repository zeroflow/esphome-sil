# Phase 6: fan-analyze Offline Core - Context

**Gathered:** 2026-11-12
**Status:** Ready for planning

<domain>
## Phase Boundary

The whole analysis chain runs offline against synthetic fans, with no hardware: versioned NDJSON recordings, a deterministic replay through the shared `model.Plant`, `fit` to a schema 2 `fan.toml`, a `verify` verdict on a held-out recording against `max(floor, k × repeatability)`, and a self-contained `report.html`. Recordings come from a model-backed FakeBoard (`model.Plant` stepped on `clock.Manual`). Requirements: ANLZ-02..06.

Not in this phase: the measuring firmware, the native API client, `sil fan-analyze run` against a board, and the host-firmware leg of synthetic recovery (Phase 7: MEAS-*, ANLZ-07). The real tolerance numbers (`floor`, `k`) are also out; they are a maintainer decision in Phase 8.

</domain>

<decisions>
## Implementation Decisions

### Synthetic recordings
- **D-01:** Synthetic recordings are made by a user-facing verb, `sil fan-analyze simulate <fan.toml> --seed N [--plan NAME|FILE] [--sample-ms 100] --out rec.ndjson`. It drives the measurement runner against the FakeBoard. Phase 7's `run` must reuse the same runner and plan code with only the `Board` implementation swapped (the `Board` seam from research ARCHITECTURE).
- **D-02:** Measurement plans are built-in Go values with a strict-TOML file override (`--plan plan.toml`, unknown keys rejected with a location, like `fanlib`). The resolved plan is copied into the recording header so a recording is self-describing.
- **D-03:** There are two built-in plans. `default` (for fitting) has an up/down sweep, steps, start/stop and a repeat block. `holdout` (for verify) uses different duty points and step sizes, an unseen mixed sequence and its own repeat block. Hold-out discipline is structural: fit and verify read different recordings.
- **D-04:** Each sample stores a device timestamp, a sequence number and a cumulative pulse count (the raw truth), plus the firmware-style 1 s reading when one is present (a cross-check, not the fit input). Fit and verify work in the count domain. Edge timestamps are not part of this phase's format. — **Reversibility:** costly — Phase 7 firmware and real recordings are written against this format; a change after Phase 7 needs a rec_schema bump and a reader for the old version.
- **D-05:** The default sample period is 100 ms, set with `--sample-ms` and recorded in the header. fit, verify and report read the period from the file and never assume it.
- **D-06:** A recording is versioned NDJSON with a header, the commanded-duty timeline and sample lines (research ARCHITECTURE: `rec_schema` 1, sha256). An unknown version or a malformed line is refused with a file:line error (SC1).

### Fit scope and output
- **D-07:** Run as `sil fan-analyze fit <rec.ndjson> --out <path> [--base <fan.toml>]`. Every value the recording observes is fitted and marked `measured`. Values the recording cannot observe (airflow, power, ref_rpm, ppr) are copied from `--base` with their original provenance. Without `--base` they are written as `unobservable`.
- **D-08:** ppr is taken as given (from `--base`, else 2) and never fitted. Fit warns in its JSON result and in the report when the fitted max rpm and the base `ref_rpm` differ by more than about 1.5×, the wrong-ppr symptom.
- **D-09:** `--out` is required and has no default. fit refuses any path that resolves inside the shipped `fans/` dir or the active `SIL_FAN_DIR` library unless `--force-library` is passed. Promotion stays a human step after the report has been reviewed.
- **D-10:** A parameter is weakly identified when the objective stays flat across its range, for example coast_tau when the plan never lets the fan coast long enough. Such a parameter is written as `unobservable` with the base or template value kept, and the reason goes into fit's JSON result and the report. Fit never writes a guessed value as `measured`.
- **D-11:** The fitted up/down curves use the plan's sweep dwell points (one point per dwell), made monotone with isotonic regression. Fit adds no points on a fixed grid.
- **D-12:** The written file goes through the template writer and round-trips through the strict loader (`Load(write(p)) == p`) (SC3).

### Verify and tolerance
- **D-13:** Repeatability comes from the held-out recording's own repeat block: the spread between the two passes, measured through the shared estimator. No extra file is needed.
- **D-14:** The verdict is made of per-test metrics, each with its own `max(floor, k × repeatability)` limit and its own pass/fail: steady rpm per sweep point (up and down), time-to-90 % per step, start and stop duty, and the RMS of the windowed rpm over the whole trace, excluding the first window after each step. The overall verdict passes only if every metric passes. Measured and replayed series go through the same estimator (SC4).
- **D-15:** Tolerance lives in code as `compare.DefaultTolerance` and is labelled `provisional` in the verdict and the report. `--tolerance tol.toml` overrides it, and the file's sha256 goes into the verdict. Phase 8 pre-registers a frozen file before the hold-out run.
- **D-16:** The verdict is JSON on stdout: `{pass, metrics[{name, value, limit, floor, k, repeatability, pass}], tolerance{source, sha256, provisional}, recording_sha256, fan_sha256}`. Exit 0 on pass and nonzero with code `tolerance_exceeded` on fail. The user chose exit 2 for input errors (bad or unknown recording). **Conflict to resolve in planning:** the existing `internal/apperr` convention is 1 = user-fixable, 2 = infra. The planner keeps the user's intent (a caller can tell a failed verdict from bad input) and either distinguishes by JSON `code` within the apperr classes or justifies a deviation.
- **D-17:** The negative acceptance test must catch realistic mistakes. Each of these must fail verify: tau_up ×2, start delay +1 s, curve shifted by 10 %, up/down curves swapped, wrong ppr. The provisional tolerance must be tight enough for all five.

### Report
- **D-18:** Run as `sil fan-analyze report --fit <rec.ndjson> [--holdout <ho.ndjson>] [--base <fan.toml>] <fan.toml> --out report.html`. Report reruns replay and verify internally (both are deterministic), so the verdict shown always matches its inputs. Without `--holdout` the report says "no verdict".
- **D-19:** Report contents: the required plots (sweep up/down, step, start/stop, measured vs model), the fitted parameters and the verdict. On top of those:
  - a provenance and inputs header (recording, fan and tolerance sha256; plan name; sample period; seed or board id; sil version)
  - a residual strip under each plot
  - the list of unobservable parameters with reasons
  - a base-vs-fitted table (when `--base` is given)
- **D-20:** Plot data is decimated (min/max buckets, about 5k points per series). The raw recording is not embedded; it is referenced by sha256.
- **D-21:** The report is byte-for-byte reproducible: no generation time, no host name, fixed number formatting. A golden-file test guards it. Vendored uPlot is inlined from `ui.FS()`, and there are no `http(s)://` references (SC5).

### Synthetic recovery acceptance (SC3)
- **D-22:** Fit recovery is checked against per-parameter bands fixed in the tests:
  - curve points within 1 quantum (30 rpm) or 3 %
  - taus within 15 %
  - start delay within one sample period
  - start and stop duty within one sweep step

  Each band is checked over several seeds on at least two synthetic fans: the shipped Arctic and a deliberately different fan.

### Amendments after research (2026-11-12, confirmed by the user)
- **D-23:** (amends D-22) The start-delay recovery band is relaxed to **0.2 s (two sample periods)**. The prototype met 0.1 s only on the high-signal fan.
- **D-24:** (amends D-14) The verify metrics add **`steady_bias_up`, `steady_bias_down` and `start_latency`**, each with its own `max(floor, k × repeatability)` limit. Without them, up/down swap and start delay +1 s pass verify (D-17).
- **D-25:** (refines D-22) The "deliberately different" synthetic fan is **fan2: ppr 4, noise 25, coast 8 s, start delay 0.9 s, start duty 0.18, stop duty 0.12**. A never-stops fan is added as a third fixture that asserts the `unobservable` path (D-10).
- **D-26:** (amends D-01) The FakeBoard advances its **own virtual time** inside its `Board` methods (no goroutine). `clock.Manual` remains the clock of the SC2 engine equivalence test.

### Amendments after plan check (2026-11-12, confirmed by the user)
- **D-27:** (amends D-07) Without `--base`, fit **omits the `[datasheet]` table**. The fitted file then has no airflow, power or ref_rpm values, and fit's JSON result and the report list them as `unobservable`. The strict loader stays unchanged (research A4).
- **D-28:** (amends D-14) The start and stop duty are scored by the RMS metrics `start_duty_rms` and `stop_duty_rms`, **plus a direct duty comparison with a limit of 2 ramp steps (0.02)**, so verify states its duty resolution explicitly.
- **D-29:** (amends D-22/D-23) A curve point within one ramp step of the start or stop duty uses a **relaxed band of 60 rpm or 10 %**. Every other point keeps 30 rpm or 3 %.
- **D-30:** `DefaultTolerance` is **tuned on seeds 1..20**. The true-fan, mutant and chain acceptance tests use **disjoint seeds, 21 and up**.
- Ramp-step tails count as D-11 dwell points (research A5). This is accepted as planned.

### Amendments after second plan check (2026-11-12, confirmed by the user)
- **D-31:** (refines D-14) Verify **scores every sweep point**, including the ones within `threshold_margin` (0.03) of the start or stop duty. Those points get a relaxed limit in the spirit of D-29, and none is skipped.
- **D-32:** (amends D-13) The repeat block has **three passes**. Repeatability is pooled over the three pairs.

### Scope correction (2026-11-13, maintainer decision after forensics)
- **D-33:** (amends D-04) `rec_schema` 1 is **provisional until the first real recording** in Phase 7. A format change there is expected. The "costly" reversibility note applies only after that recording.
- **D-34:** (amends D-15, D-22, D-30) The recovery bands and `DefaultTolerance` are **regression checks of the tooling on synthetic fans**, not acceptance of real fans. No further seed, band or tolerance tuning happens in this phase; open seed items are revisited on real data.
- **D-35:** The statement under Specific Ideas that Phase 6 "still stays offline" although hardware time is not scarce was the wrong call. The maintainer's "i have lots of boards" meant real data should lead. Phase 7 is bench-first.

### Claude's Discretion
- The exact NDJSON field names, the header layout and the plan TOML schema, within D-02..D-06.
- The concrete step, dwell and settle values of the `default` and `holdout` plans, and the starting values of `DefaultTolerance`. They must satisfy D-17 and D-22, and the research proposals in FEATURES §Outputs and ARCHITECTURE §9 are the starting point.
- Window phase alignment between measured and replayed series (PITFALLS 18): align the window starts or marginalise the phase. Record the offset in the verdict and the report.
- The optimiser: Nelder-Mead multi-start over `replay.Run` first, with LM and a numeric Jacobian only if the research or tests show Nelder-Mead is not robust. The threshold for "flat objective" in D-10 is also open.
- The package layout: research proposes `internal/replay` and `internal/analyze/{recording,measure,fit,compare,report}`.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Phase scope and requirements
- `.planning/ROADMAP.md` §Phase 6 — goal, success criteria SC1-SC5, research questions
- `.planning/REQUIREMENTS.md` — ANLZ-02..06 (this phase), ANLZ-07 (Phase 7, explains the split), ANLZ-08/09 (deferred)
- `.planning/STATE.md` §Blockers/Concerns — the Phase 6 fit-identifiability concern and the Phase 8 tolerance ownership

### Design research
- `.planning/research/ARCHITECTURE.md` — the `model.Plant` and `internal/replay` design, the `internal/analyze/*` layout, the `Board` seam with `FakeBoard`, the CLI verb table, §9 deterministic replay on the Manual clock and the engine equivalence test, the shared estimator
- `.planning/research/PITFALLS.md` — Pitfalls 2 and 18 (count domain, window alignment), 23 (deterministic noise), 24 (template writer, round-trip), 28 (pre-registered tolerance, hold-out), 34 (report: single file, no CDN, reproducible)
- `.planning/research/STACK.md` — hand-rolled fitting (isotonic plus Nelder-Mead, no gonum), the `text/template` fan.toml writer, the inlined-uPlot report approach, the tach estimator notes
- `.planning/research/FEATURES.md` — measurement procedures, repeatability, the outputs and tolerance proposal table
- `.planning/research/SUMMARY.md` — consolidated v0.2.0 decisions

### Prior phase context
- `.planning/phases/04-fan-model-v2/` — schema 2 and provenance (`unobservable`), tach quantisation, noise seed, start/stop semantics
- `.planning/phases/05-fault-injection/` — `model.Faults` on the plant (a replay must run with a fault-free plant unless a recording says otherwise)

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- `internal/model/plant.go`: `NewPlant(params, port, seed)`, `Step(duty, dt)`, `Frame()`, `Reading()`, `Shaft()`. Replay and FakeBoard both drive this one type.
- `internal/clock/manual.go`: `clock.Manual` (`Advance`, `BlockUntil`, timers) for the FakeBoard and the engine equivalence test.
- `internal/engine/engine.go:32-33`: `tick = 10 ms`, `rpmFrameStep = 50 ms`. Replay must use the same constants, ideally shared rather than copied.
- `internal/fanlib`: strict schema 2 loader (`Load`, located errors, provenance incl. `unobservable`). The fit writer must round-trip through it.
- `ui.FS()` (`ui/embed.go`) with `ui/web/vendor/uPlot.iife.min.js` and `uPlot.min.css`, to inline in `report.html`.
- `internal/apperr`: exit classes (`ExitFailed = 1` user-fixable, `ExitInfra = 2`) and the JSON error shape.
- `fans/arctic-p12-pwm-pst.toml`: a reference schema 2 file with a provenance block, the first synthetic-fan source and a `--base` example.

### Established Patterns
- Kong CLI in `internal/cli/cli.go`. `fan-analyze` is a new verb group that needs no `sil up`, run dir or control socket. It writes JSON results on stdout and logs on stderr.
- A wall-clock lint bans `time.Now` and stdlib timeouts. A global-rand lint covers `internal/model`. The analysis code must stay clock-free and seeded.
- Strict TOML with `DisallowUnknownFields` and file:line:col errors, used for the plan and tolerance files.

### Integration Points
- `internal/cli`: new `FanAnalyze` command struct with `simulate`, `fit`, `verify` and `report` (Phase 7 adds `run`).
- Engine equivalence test (SC2): the engine on `clock.Manual` with a fake firmware socket peer, against `replay.Run` with the same script.

</code_context>

<specifics>
## Specific Ideas

- The user has many Rev 3.3 boards available, so hardware time is not scarce for Phase 7/8. Phase 6 still stays offline because synthetic fans with known parameters are the only way to prove the fitter on its own.
- The base-vs-fitted table should read like "assumed tau_up 1.0 → measured 1.7", so the report shows directly which assumptions (A1) the measurement closed.

</specifics>

<deferred>
## Deferred Ideas

- Fit uncertainty / confidence intervals per parameter: ANLZ-08 (future).
- Wear check against a baseline: ANLZ-09 (future).
- Edge-timestamp recordings: only if the Phase 7 spike S1 shows counts are insufficient.
- Parallel multi-port measurement: after single-port repeatability is proven (research FEATURES).

</deferred>

---

*Phase: 06-fan-analyze-offline-core*
*Context gathered: 2026-11-12*
