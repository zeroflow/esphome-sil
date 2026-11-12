# Phase 6: fan-analyze Offline Core - Research

**Researched:** 2026-11-12
**Domain:** System identification of a fan plant from cumulative tach pulse counts, offline, in Go; NDJSON recording format; held-out verification with a stated tolerance; self-contained HTML report
**Confidence:** MEDIUM-HIGH. Code integration points were read in full this session (HIGH). The identifiability, optimiser and tolerance numbers below come from a scratch Go prototype run against a copy of the real `internal/model` (observed, not assumed), but only on synthetic fans with the model's own noise, so they bound what is possible rather than predict real-fan behaviour (MEDIUM).

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

**Synthetic recordings**
- **D-01:** Synthetic recordings are made by a user-facing verb, `sil fan-analyze simulate <fan.toml> --seed N [--plan NAME|FILE] [--sample-ms 100] --out rec.ndjson`. It drives the measurement runner against the FakeBoard. Phase 7's `run` must reuse the same runner and plan code with only the `Board` implementation swapped (the `Board` seam from research ARCHITECTURE).
- **D-02:** Measurement plans are built-in Go values with a strict-TOML file override (`--plan plan.toml`, unknown keys rejected with a location, like `fanlib`). The resolved plan is copied into the recording header so a recording is self-describing.
- **D-03:** There are two built-in plans. `default` (for fitting) has an up/down sweep, steps, start/stop and a repeat block. `holdout` (for verify) uses different duty points and step sizes, an unseen mixed sequence and its own repeat block. Hold-out discipline is structural: fit and verify read different recordings.
- **D-04:** Each sample stores a device timestamp, a sequence number and a cumulative pulse count (the raw truth), plus the firmware-style 1 s reading when one is present (a cross-check, not the fit input). Fit and verify work in the count domain. Edge timestamps are not part of this phase's format. — **Reversibility:** costly — Phase 7 firmware and real recordings are written against this format; a change after Phase 7 needs a rec_schema bump and a reader for the old version.
- **D-05:** The default sample period is 100 ms, set with `--sample-ms` and recorded in the header. fit, verify and report read the period from the file and never assume it.
- **D-06:** A recording is versioned NDJSON with a header, the commanded-duty timeline and sample lines (research ARCHITECTURE: `rec_schema` 1, sha256). An unknown version or a malformed line is refused with a file:line error (SC1).

**Fit scope and output**
- **D-07:** Run as `sil fan-analyze fit <rec.ndjson> --out <path> [--base <fan.toml>]`. Every value the recording observes is fitted and marked `measured`. Values the recording cannot observe (airflow, power, ref_rpm, ppr) are copied from `--base` with their original provenance. Without `--base` they are written as `unobservable`.
- **D-08:** ppr is taken as given (from `--base`, else 2) and never fitted. Fit warns in its JSON result and in the report when the fitted max rpm and the base `ref_rpm` differ by more than about 1.5×, the wrong-ppr symptom.
- **D-09:** `--out` is required and has no default. fit refuses any path that resolves inside the shipped `fans/` dir or the active `SIL_FAN_DIR` library unless `--force-library` is passed. Promotion stays a human step after the report has been reviewed.
- **D-10:** A parameter is weakly identified when the objective stays flat across its range, for example coast_tau when the plan never lets the fan coast long enough. Such a parameter is written as `unobservable` with the base or template value kept, and the reason goes into fit's JSON result and the report. Fit never writes a guessed value as `measured`.
- **D-11:** The fitted up/down curves use the plan's sweep dwell points (one point per dwell), made monotone with isotonic regression. Fit adds no points on a fixed grid.
- **D-12:** The written file goes through the template writer and round-trips through the strict loader (`Load(write(p)) == p`) (SC3).

**Verify and tolerance**
- **D-13:** Repeatability comes from the held-out recording's own repeat block: the spread between the two passes, measured through the shared estimator. No extra file is needed.
- **D-14:** The verdict is made of per-test metrics, each with its own `max(floor, k × repeatability)` limit and its own pass/fail: steady rpm per sweep point (up and down), time-to-90 % per step, start and stop duty, and the RMS of the windowed rpm over the whole trace, excluding the first window after each step. The overall verdict passes only if every metric passes. Measured and replayed series go through the same estimator (SC4).
- **D-15:** Tolerance lives in code as `compare.DefaultTolerance` and is labelled `provisional` in the verdict and the report. `--tolerance tol.toml` overrides it, and the file's sha256 goes into the verdict. Phase 8 pre-registers a frozen file before the hold-out run.
- **D-16:** The verdict is JSON on stdout: `{pass, metrics[{name, value, limit, floor, k, repeatability, pass}], tolerance{source, sha256, provisional}, recording_sha256, fan_sha256}`. Exit 0 on pass and nonzero with code `tolerance_exceeded` on fail. The user chose exit 2 for input errors (bad or unknown recording). **Conflict to resolve in planning:** the existing `internal/apperr` convention is 1 = user-fixable, 2 = infra. The planner keeps the user's intent (a caller can tell a failed verdict from bad input) and either distinguishes by JSON `code` within the apperr classes or justifies a deviation.
- **D-17:** The negative acceptance test must catch realistic mistakes. Each of these must fail verify: tau_up ×2, start delay +1 s, curve shifted by 10 %, up/down curves swapped, wrong ppr. The provisional tolerance must be tight enough for all five.

**Report**
- **D-18:** Run as `sil fan-analyze report --fit <rec.ndjson> [--holdout <ho.ndjson>] [--base <fan.toml>] <fan.toml> --out report.html`. Report reruns replay and verify internally (both are deterministic), so the verdict shown always matches its inputs. Without `--holdout` the report says "no verdict".
- **D-19:** Report contents: the required plots (sweep up/down, step, start/stop, measured vs model), the fitted parameters and the verdict. On top of those:
  - a provenance and inputs header (recording, fan and tolerance sha256; plan name; sample period; seed or board id; sil version)
  - a residual strip under each plot
  - the list of unobservable parameters with reasons
  - a base-vs-fitted table (when `--base` is given)
- **D-20:** Plot data is decimated (min/max buckets, about 5k points per series). The raw recording is not embedded; it is referenced by sha256.
- **D-21:** The report is byte-for-byte reproducible: no generation time, no host name, fixed number formatting. A golden-file test guards it. Vendored uPlot is inlined from `ui.FS()`, and there are no `http(s)://` references (SC5).

**Synthetic recovery acceptance (SC3)**
- **D-22:** Fit recovery is checked against per-parameter bands fixed in the tests:
  - curve points within 1 quantum (30 rpm) or 3 %
  - taus within 15 %
  - start delay within one sample period
  - start and stop duty within one sweep step

  Each band is checked over several seeds on at least two synthetic fans: the shipped Arctic and a deliberately different fan.

### Claude's Discretion
- The exact NDJSON field names, the header layout and the plan TOML schema, within D-02..D-06.
- The concrete step, dwell and settle values of the `default` and `holdout` plans, and the starting values of `DefaultTolerance`. They must satisfy D-17 and D-22, and the research proposals in FEATURES §Outputs and ARCHITECTURE §9 are the starting point.
- Window phase alignment between measured and replayed series (PITFALLS 18): align the window starts or marginalise the phase. Record the offset in the verdict and the report.
- The optimiser: Nelder-Mead multi-start over `replay.Run` first, with LM and a numeric Jacobian only if the research or tests show Nelder-Mead is not robust. The threshold for "flat objective" in D-10 is also open.
- The package layout: research proposes `internal/replay` and `internal/analyze/{recording,measure,fit,compare,report}`.

### Deferred Ideas (OUT OF SCOPE)
- Fit uncertainty / confidence intervals per parameter: ANLZ-08 (future).
- Wear check against a baseline: ANLZ-09 (future).
- Edge-timestamp recordings: only if the Phase 7 spike S1 shows counts are insufficient.
- Parallel multi-port measurement: after single-port repeatability is proven (research FEATURES).
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| ANLZ-02 | A measurement is stored as a versioned NDJSON recording (sequence, device-stamped samples, metadata) that fit, replay and report read offline | §Recording format (strict reader, caps, located errors, `rec_schema` 1, `Plant.Pulses()` needed for cumulative counts); §FakeBoard |
| ANLZ-03 | Replaying a recording's duty sequence through the model gives the same trace as the running engine on the Manual clock | §Engine equivalence (feasible with the existing harness; shared constants; replay must copy the engine's tick/frame/sample phases) |
| ANLZ-04 | `sil fan-analyze fit` turns a recording into a schema 2 `fan.toml` (template, strict loader, never auto-promoted), marking unobservable parameters | §Fit algorithm (curves from dwell tails + PAV, threshold scans, Nelder-Mead on 4 continuous parameters, profile-flatness rule for D-10); §fanlib additions; §Library-write guard |
| ANLZ-05 | `sil fan-analyze verify` gives a JSON pass/fail verdict against `max(floor, k × repeatability)`, both series through the same estimator | §Shared estimator; §Tolerance method and starting values; §D-17 acceptance results; §D-16 exit-code resolution |
| ANLZ-06 | `sil fan-analyze report` writes one self-contained `report.html` with measured vs model plots, fitted parameters and the verdict | §Report (inline uPlot from `ui.FS()`, banner strip for the zero-`http` rule, decimation, reproducibility, offline browser check via `cdptest`) |
</phase_requirements>

## Summary

The whole chain is buildable with the standard library plus what the repo already vendors; no new module is needed. The load-bearing facts are: (1) `model.Plant` already counts exact whole pulses per 100 ms noise bucket, keyed by a stateless hash, so a recording of cumulative counts at 100 ms is the natural raw truth and replay is deterministic and fast (one 600 s replay at the engine's 10 ms tick costs about 4 ms, at a 100 ms tick about 0.35 ms) `[VERIFIED: scratch prototype]`. (2) The one model change the phase needs is an exported cumulative pulse count (`Plant.Pulses()`); everything else (constants, `Frame`, `Reading`) exists. (3) Nelder-Mead over the four continuous parameters (tau_up, tau_down, coast_tau, start delay) in log space is robust with 3 multi-starts; LM is not needed. Thresholds (start/stop duty) are discrete and must be found by a grid scan, never by Nelder-Mead.

What the prototype changes about the plan: start delay is the weakest continuous parameter (D-22's "within one sample period" is met by a good plan on a high-signal fan but not reliably: Arctic max error 0.10 to 0.17 s depending on plan, rms 0.045 to 0.07 s), and the stop duty is weakly identified for a slow, low-pulse-rate, noisy fan (flat objective across 0.01 to 0.14 duty with a 15 s dwell). The "deliberately different fan" for D-22 should therefore be chosen with enough pulse rate (ppr 4, noise 25 rpm recovers every parameter inside the bands), and the flat-objective rule of D-10 must be implemented as a profile test, because the failure is silent otherwise. The five D-17 mistakes all fail verify on three different synthetic fans (worst-metric margin 1.3 to 2.2× for the subtle ones) only if the tolerance has aggregate bias metrics and a start-latency metric in addition to the per-point metrics of D-14; per-point limits alone cannot catch "up/down swapped" or "start delay +1 s" on a fan with this noise.

**Primary recommendation:** Build `replay` first with the engine equivalence test (it proves the shared code path and fixes the cadence constants), then the recording format and `measure` with a virtual-time FakeBoard, then the estimator and fit as a stage pipeline (curves, threshold scans, Nelder-Mead, profile flatness), then `compare`, then `report`. Treat `DefaultTolerance` as a calibration task: ship a test that runs at least 20 seeds on three synthetic fans and asserts both "correct fit passes" and "all five mutants fail", and tune the floors against it.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Plant physics, tach pulse counting, noise | `internal/model` | — | Pure, deterministic, already the single code path; only an accessor is added |
| Deterministic replay of a duty script | `internal/replay` | `internal/model` | Plain loop on the engine's tick constants, no clock, no goroutines |
| Engine-equivalence proof | `internal/engine` tests | `internal/replay` | Needs the engine harness on `clock.Manual`; analyze code must never import engine |
| Recording format, strict reader/writer | `internal/analyze/recording` | — | File contract shared by fit, verify, report, Phase 7 |
| Plan values, runner, `Board` seam, FakeBoard | `internal/analyze/measure` | `internal/model` | The runner is reused unchanged by Phase 7's `run` |
| Estimator, fit, flatness | `internal/analyze/fit` (estimator in a small shared package) | `internal/replay` | Objective is the replay; estimator is shared with compare |
| Tolerance and verdict | `internal/analyze/compare` | estimator | Same estimator on measured and replayed series |
| fan.toml load by path, template writer | `internal/fanlib` | — | The loader owns the schema; the writer must live next to it so it cannot drift |
| report.html | `internal/analyze/report` | `ui` (vendored uPlot) | Server-side HTML plus inlined JS; browser only renders |
| CLI verbs, exit codes, JSON stdout | `internal/cli` | `internal/apperr` | Existing kong grammar and error contract |
| Library-write guard | `internal/cli` (or `analyze/fit`) | `internal/fanlib` | Path policy needs `SIL_FAN_DIR` and the repo `fans/` location |

## Standard Stack

### Core
| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| Go stdlib (`encoding/json`, `bufio`, `crypto/sha256`, `text/template`, `html/template`, `math`, `sort`, `slices`, `embed`, `io/fs`) | Go 1.27.3 | Recording I/O, fit numerics, writer, report | Project constraint: stdlib first; `go version` on this host prints `go1.27.3 linux/amd64` `[VERIFIED: go version]` |
| `github.com/alecthomas/kong` | v1.17.0 (already in go.mod) | `fan-analyze` verb group | Existing CLI grammar; a `FanAnalyze` field becomes `sil fan-analyze` by kong's kebab-case naming `[ASSUMED]` (kong derives names from field names; confirm with a test of `--help`) |
| `github.com/pelletier/go-toml/v2` | v2.4.3 (already in go.mod) | Strict decode of plan and tolerance files (`DisallowUnknownFields`) | Same strictness and `decodeError` located-error approach as `fanlib` `[VERIFIED: internal/fanlib/v2.go:133-136]` |
| Vendored uPlot | 1.6.32 | Plots in `report.html` | Already vendored and hash-pinned under `ui/web/vendor/` `[VERIFIED: ui/web/vendor/VENDOR.md]` |

### Supporting
| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `internal/cdptest` | in repo | Open `report.html` in headless Chrome with the network blocked | The "opens offline in a browser" check of SC5; Chrome is at `/usr/bin/google-chrome` `[VERIFIED: which]` |

### Alternatives Considered
| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| Hand-rolled Nelder-Mead + PAV | `gonum.org/v1/gonum` | Already rejected in milestone STACK.md (no LM, no isotonic, heavy tree) `[CITED: .planning/research/STACK.md:75]` |
| LM with numeric Jacobian | Nelder-Mead | Not needed: NM with 3 multi-starts recovered every continuous parameter on three fans (see Fit) |
| go-toml `Marshal` for the fan file | `text/template` | go-toml's encoder emits no comments; provenance comments matter `[CITED: .planning/research/STACK.md:93]` |

**Installation:** none. No new dependency.

## Package Legitimacy Audit

This phase installs no external package: stdlib, `kong`, `go-toml/v2` (both already in `go.mod`) and the already vendored uPlot only. The `package-legitimacy` gate is not applicable. **Packages removed due to [SLOP] verdict:** none. **Packages flagged [SUS]:** none.

## Architecture Patterns

### System Architecture Diagram

```
                        sil fan-analyze simulate <fan.toml> --seed N --plan P
                                      |
  plan (built-in Go value | --plan toml) --resolve--> resolved plan (flat segment list)
                                      |
                    measure.Runner(plan, Board) --Hold(d)/SetDuty--> Board
                                      |                                 |
                        FakeBoard (own virtual time) <--steps-- model.Plant (noise seed, port 1)
                                      |  samples: seq, t_us, cumulative pulses n, 1 s reading r
                                      v
                       recording.Write  --> rec.ndjson  (hdr + cmd lines + sample lines; sha256 of the bytes)
                                      |
        +-----------------------------+-------------------------------+
        v                             v                               v
   fit <rec> [--base]           verify <fan.toml> <holdout>      report --fit <rec> [--holdout] <fan.toml>
   recording.Read (strict)      recording.Read + fanlib.LoadFile      (re-runs replay + verify internally)
        |                             |                               |
   estimator: curves from dwell  replay.Run(fan, noise off,        decimate, inline uPlot (banner stripped),
   tails -> PAV; threshold grid  holdout cmd timeline)             residual strips, tables, golden bytes
   scan; Nelder-Mead x3 starts       |
   (replay.Run in objective);    estimator (same func) on measured and replayed
   profile flatness -> D-10          |
        |                       compare: per-metric max(floor, k*rep) -> verdict JSON
   fanlib.Marshal (template) -> fan.toml  (round-trips through the strict loader;
   path guard refuses fans/ and SIL_FAN_DIR unless --force-library)   exit 0, or tolerance_exceeded exit 1)
```

### Recommended Project Structure
```
internal/
├── model/            # + Plant.Pulses(); + exported Tick, FrameStep, SampleStep (engine aliases them)
├── replay/           # Run(params, script, Options) -> trace; no clock, no goroutines
├── fanlib/           # + LoadFile/Parse (by path or bytes), + Marshal (text/template writer)
├── analyze/
│   ├── recording/    # strict NDJSON reader/writer, caps, sha256, rec_schema 1
│   ├── measure/      # Plan (resolve, strict TOML), Runner, Board interface, FakeBoard
│   ├── estimate/     # the one shared estimator (windows over cumulative counts)
│   ├── fit/          # curves, PAV, threshold scans, Nelder-Mead, flatness
│   ├── compare/      # Tolerance, DefaultTolerance, Verdict
│   └── report/       # html/template + inlined uPlot + golden test
└── cli/analyze.go    # FanAnalyze{Simulate,Fit,Verify,Report}Cmd
```

### Pattern 1: One shared estimator on cumulative device-stamped counts
**What:** `estimate` exposes `Counts` (device times in µs, cumulative pulses, linear interpolation `At(t)`) and `Rate(t0, t1, ppr) = (C(t1)-C(t0))*60/(ppr*(t1-t0))`. Fit, verify and report call only this. The replay output is converted into the same `Counts` type (sampled at the recording's own times), so measured and replayed series cannot take different paths.
**When to use:** every comparison. Never compare an rpm series from one path with a count series from another.
**Example:** (prototype, observed)
```go
// Source: scratch prototype this session; window ending at sample k of length w seconds.
func winW(c []int64, k int, ppr, w float64) float64 {
	n := int(w / samplePeriod)
	if k < n { return math.NaN() }
	return float64(c[k]-c[k-n]) * 60 / (ppr * w)
}
```
Planner note: implement `At(t)` by linear interpolation so irregular device stamps (Phase 7) work; the prototype used a fixed 100 ms grid only.

### Pattern 2: Fit as a pipeline of identifiable stages
**What:** (1) curves from dwell tails (last 5 s of each sweep dwell, `Rate`), (2) PAV isotonic regression per curve, (3) threshold grid scans (start duty over the ramp-up window; stop duty over the sweep-down plus ramp-down window, rebuilding the curve per candidate by dropping points below the candidate), (4) Nelder-Mead on `(ln tau_up, ln tau_down, ln coast_tau, ln delay)` with 3 starts at tau multipliers 1, 0.4, 2.5 around generic priors, objective = sum of squared 0.5 s count increments between recording and noise-free replay, (5) re-scan thresholds with the fitted taus, refit, (6) optional profile of the stop duty (re-optimise taus per candidate), (7) extend the curves' low ends with ramp-step tails, (8) flatness test, (9) write.
**When to use:** always in this order; the stages are separately testable.

### Anti-Patterns to Avoid
- **Nelder-Mead on thresholds:** the objective is piecewise constant in `start.duty`/`stop.duty` across a ramp step; use a grid scan over the ramp duties.
- **Fitting 0.1 s count increments:** the objective noise is dominated by pulse quantisation; 0.5 s increments gave rms error about 2 to 3 times lower than 0.1 s increments on delay and taus `[VERIFIED: scratch prototype]` (tau_up Arctic rms 0.046 vs 0.173, delay rms 0.069 vs 0.140).
- **Letting a curve point absorb a coasting dwell:** a dwell below the stop duty that is still decaying looks like a low steady rpm; the curve point it creates mimics the coast and makes the stop duty unidentifiable. Rebuild the curve per stop candidate (drop points below it) and flag flat profiles.
- **Replaying with the recording's seed or noise on:** verify replays with noise off (`Tach.NoiseRPM = 0` on a clone); a real recording has no known seed.
- **Importing `engine` or `supervisor` from `analyze/*`:** keep the dependency direction of ARCHITECTURE (`analyze` imports `model`, `fanlib`, `replay`, `clock`, `ui`).

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| fan.toml parsing | A second parser for fit/verify | New exported `fanlib.LoadFile(path)` / `fanlib.Parse(file, data)` wrapping the existing `loadFrom` logic | Only `Load(id)` is exported today `[VERIFIED: internal/fanlib/fanlib.go:76]`; the strict rules and located errors must stay in one place |
| Pulse counting | Re-deriving counts from rpm in the FakeBoard | `Plant.Pulses()` (new accessor on `tach.total`) | The plant already counts exact whole pulses per bucket with faults applied |
| Noise | A new RNG | The plant's keyed hash `z(seed, port, bucket)` | MODEL-10 determinism and the global-rand lint under `internal/model` |
| TOML strictness | Hand validation of unknown keys | `toml.NewDecoder(...).DisallowUnknownFields()` plus the `decodeError` mapping in fanlib | Same file:line:col contract |
| JSON in HTML | String concatenation | `encoding/json` (escapes `<`, `>`, `&`) inside `<script type="application/json">`, or `html/template` contexts | `</script>` breakout from fan names and sources |
| Browser check | A new headless launcher | `internal/cdptest.Launch` with `Offline: true` and `Page.Requests()` | Already used by `uitest` and `e2e` |

**Key insight:** every piece of physics is already in `model.Plant`; the phase is plumbing, estimation and honesty about what cannot be identified, not new modelling.

## Verified Findings (answers to the open questions)

### 1. What is identifiable from cumulative counts at 100 ms `[VERIFIED: scratch prototype, 12 seeds per fan]`

Prototype: copy of `internal/model` plus a `Pulses()` accessor, the default plan of §Plans, three synthetic fans, noise-free replay in the objective. Relative or absolute error of the recovered value vs the known value, max over 12 seeds (rms in brackets), plan with 30 s low-end dwells and 6 s ramp dwells:

| Parameter | Arctic (ppr 2, noise 20) | fan2 (ppr 4, noise 25) | slow (ppr 2, noise 40) |
|-----------|--------------------------|------------------------|------------------------|
| tau_up | 8 % (4.6 %) | 4.7 % (2.7 %) | 11 % (4.2 %) |
| tau_down | 9.6 % (5.5 %) | 7.2 % (4.1 %) | 6.4 % (4.3 %) |
| coast_tau | 9.6 % (4.0 %) | 3.5 % (1.6 %) | 4.3 % (1.9 %) |
| start delay | 0.10 s (0.045 s) | 0.078 s (0.041 s) | 0.13 s (0.065 s) |
| start duty | exact | exact | exact |
| stop duty | 0.01 | exact | 0.11 (2 of 12 seeds wrong) |

- **Taus (all three) are identifiable** and fall inside the 15 % band of D-22. The coast tau comes from the stop test and the ramp-down tail; tau_up and tau_down from the steps and sweeps.
- **Start delay is the weak continuous parameter.** It only enters on from-rest starts (three in the default plan) and trades off against tau_up in the first second of a start. With the earlier plan (3 s ramp dwell, 15 s low dwells) Arctic's max error was 0.17 s and the slow fan's 0.42 s. "Within one sample period (0.1 s)" is met for fan2 and borderline for Arctic. Recommend the planner either relax the band to 2 sample periods or accept that it is a statistical band over 8 to 20 seeds `[ASSUMED: needs user confirmation, see Assumptions A1]`.
- **Stop duty is weakly identified for slow, noisy, low-pulse-rate fans.** With a 15 s dwell the objective was flat from stop = 0.01 to 0.14 (the true value 0.12): a decaying coast at tau 11 s mimics a low regulated target. Longer low-end dwells (30 s) and 6 s ramp dwells reduced it to 2 wrong seeds of 12, still not zero, even with a per-candidate profile. That is exactly the D-10 case; the fitter must say so.
- **Never-stops (hold) fans:** the profile test flags `coast_tau` exactly flat (delta objective 0.0 at ×0.5 and ×2) and the stop duty at 0 `[VERIFIED: scratch prototype]`. The fit must then write `stop.duty = 0` (loader rule: first `curve.up` point at duty 0 with rpm > 0, taken from the rest dwell), and mark `start.duty`, `start.delay_s`, `dynamics.coast_tau_s` as `unobservable`, keeping base/template values. The replay used inside the fit for a hold fan must build `BelowMin = "hold"` params; with `"stop"` the delay stays spuriously "identifiable" (delta objective about 100σ²).

### 2. Nelder-Mead robustness `[VERIFIED: scratch prototype]`

- 3 starts (tau multipliers 1, 0.4, 2.5 around generic priors 1, 2.5, 5 s and 0.3 s delay), simplex scale 0.5 in log space then 0.15, 400 evaluations per run, relative tolerance 1e-6: every continuous parameter recovered on all three fans and 36 recordings; no divergence.
- Cost: one fit ≈ 0.4 to 0.7 s plain (about 650 to 750 objective evaluations), 2.7 to 3.3 s under `-race`, with the objective replayed at a **100 ms tick**. The 10 ms-tick and 100 ms-tick pulse traces were identical except one off-by-one pulse in 9600 samples (float edge, tolerated by the 0.5 s increment objective). Use 10 ms only where the contract needs bit-identity (SC2).
- Profiling the stop duty by re-optimising the taus for each of 31 candidates costs about 1.7 to 3 s. It rescued some seeds but is not a guarantee; keep it optional, and always run the flatness test.
- **No LM fallback is needed.** The remaining risk is real-fan model misfit (Phase 8), not the optimiser.

### 3. The shared estimator and window alignment

- Define the estimator on **cumulative counts at device time**, not on rpm values. Windows are formed from the same device-time boundaries on both series, so the window phase offset is 0 by construction. Record `window: {len_s, stride_s, offset_s: 0}` in the verdict and report. The residual phase effect is quantisation: replay counts are whole pulses from a phase starting at 0, the measured count has an unknown phase, so any window differs by at most one pulse (±30 rpm for 1 s at ppr 2, ±6 rpm for a 5 s steady tail).
- Windows used (all prototype-validated): steady tail = last 5 s of a dwell; RMS metric = 1 s windows at 0.5 s stride, excluding every window whose end lies within 1 s after a command change; time-to-90 % = crossing of a 2 s window series, reported minus W/2 (1 s windows jitter ±1.5 s on slow decays: a 90 % crossing of a first-order tail has slope only `0.1·span/tau`).
- **Crossing and onset detectors must be noise-robust.** "First time windowed rpm < 60" (stop onset) is biased early by noise dips; "time at which the last 20 pulses begin" is biased by the model's noise clipping at low rpm. Neither worked. What worked: start latency = first time `C - C0 >= 3` pulses after a from-rest step (monotone, noise-free before the start), and for start/stop duty a windowed-rpm RMS over the ramp windows (below).

### 4. Tolerance method and starting values `[VERIFIED: scratch prototype, tuned on 20 seeds]`

Repeatability from the held-out recording's repeat block (D-13) gives, with two passes, only 2 to 3 pairs per metric class and was noisy (steady-tail rep from 2 to 22 rpm across seeds). Findings:

- **The two passes must start from the same dynamic state.** In the first design pass 1 began after the stop test and pass 2 after pass 1; the RMS repeatability came out 44 rpm against a true noise of about 26. Fix: a 20 s lead-in at the repeat duty, then `[0.75 for 15 s, 0.4 for 15 s]` twice (holdout; default uses 0.9/0.5). Repeatability RMS then came out 24 rpm.
- **Repeatability as a pooled single-run sigma:** `r = sqrt(mean((a-b)^2 / 2))` over all pairs. With deterministic seeded noise it is non-zero (noise buckets differ in plant time); for a `noise_rpm = 0` fan it is ≈ 0 to 4 rpm and the floor dominates. Verified: a noise-0 Arctic verified with its fitted parameters passed 20 of 20 seeds, worst metric at 0.42 of its limit.
- **k × r alone is too small for a gate with a 2-pair r, and too large for the RMS metric.** For steady points `3·r` was 6 to 24 rpm (below the floor); for RMS `3·r = 73` to `133` rpm and let tau ×2, up/down swap and 10 % shift pass the RMS metric. Treat `k × r` as a guard that scales with a noisy fan, and size the floors from the noise: recommend a repeat block with 3 passes (6 pairs) in the default plan.
- Starting `DefaultTolerance` that held (Arctic 20/20, noise-0 Arctic 20/20, fan2 17/20 correct fits pass; all five mutants fail on all three fans):

| Metric (D-14 plus two additions) | Floor | k | Notes |
|----------------------------------|-------|---|-------|
| `steady_<dir>_<duty>` (5 s tail, per sweep point) | max(30 rpm, 3 % of replay rpm) | 3 | Skip points within 0.03 duty above the start duty (up) or the stop duty (down) |
| `steady_bias_up`, `steady_bias_down` (mean signed relative error over the points of a direction, **addition**) | 2 % | n/a | The only metric that catches "up/down swapped" and "curve +10 %" with margin 2 to 6× |
| `t90_<step>` (|Δrpm| ≥ 500, 2 s window, minus W/2) | max(1.2 s, 35 %·replay t90) | 3 | 25 % false-failed fan2 (tau_down 4 s) twice in 20 seeds |
| `start_latency` (time to first 3 pulses after a from-rest step, **addition**) | 0.5 s | n/a | Catches "start delay +1 s" (ratio 1.8 to 2.2) |
| `rms_rampup`, `rms_rampdown` (1 s windows over the ramp windows) | 40 rpm | n/a | Catches a stop/start duty off by two steps and ppr errors |
| `rms_windowed` (whole trace, excluding the first window after each step) | 40 rpm | 2 to 3 | Correct fit 26 rpm; not discriminating for tau ×2; keep as the overall guard |

  The additions (`steady_bias_*`, `start_latency`) go beyond the list in D-14 but each is still "a per-test metric with its own limit"; flag them to the user (Assumptions A3).
- **Remaining false-fail source:** per-point steady limits near thresholds (fan2 at 0.18 = its start duty, sweepdown 0.12 near stop) and t90 on slow fans. The planner must schedule the calibration test as a task with a tuning loop, not as a one-shot constant. Phase 8 freezes the real numbers.

### 5. D-17 acceptance results `[VERIFIED: scratch prototype, mutants of both the fitted and the true fan]`

All five mutants fail on Arctic, fan2 and noise-0 Arctic. Failing metrics and worst margin (value/limit):

| Mistake | Arctic | fan2 | Metric that catches it |
|---------|--------|------|------------------------|
| tau_up ×2 | 8 to 9 metrics, worst 1.4 to 1.7 | 4 to 8 metrics, worst 1.3 to 1.8 | `t90_*` of up steps (floor 35 % lowers the margin; keep this in mind) |
| start delay +1 s | 1 metric, 2.2 | 1 metric, 1.8 | `start_latency` only |
| curve +10 % | 17 to 24 metrics, 4.5 | 17 to 22, 4.4 to 4.9 | `steady_bias_*`, most steady points |
| up/down swapped | 10 to 12 metrics, 2.1 | 5 to 16, 4.1 to ∞ | `steady_bias_down` (per-point alone fails only marginally) |
| wrong ppr (×2 and ÷2) | 25 to 37 metrics, ∞ | 22 to 24, 13 to ∞ | everything |

The margins for tau ×2 and delay +1 s are the thin ones (1.3 to 2×): keep `start_latency` and the up-step `t90` metrics in the verdict, and keep the calibration test.

### 6. Fit recovery bands for D-22 `[VERIFIED: scratch prototype]`

- **Curve points (30 rpm or 3 %):** Arctic 305 of 305 points inside (worst 27 rpm); fan2 242 of 252 (worst 46 rpm, 13 %), all violations at the lowest dwell adjacent to the start/stop thresholds. Recommend the band "30 rpm or 3 %, except points within one ramp step of start/stop duty: 60 rpm or 10 %", or take those points from ramp-step tails (see Plans).
- **Taus 15 %:** met everywhere (max 11 %).
- **Delay:** see Finding 1.
- **Start duty:** exact at the 0.01 ramp resolution. **Stop duty:** exact on Arctic and fan2; use fan2 (not `slow`) as the second fan and treat a flat stop duty as `unobservable`, per D-10.
- **noise_rpm** (not banded in D-22 but "observed"): estimate = pooled sd of non-overlapping 1 s window rpm about each steady dwell mean (dwells ≥ 14 s, rpm ≥ 100, last 8 s) minus `q²/6` with `q = 60/ppr` (variance of count quantisation). Arctic 20.4 vs 20 true; fan2 30.7 vs 25 true (+23 %); noise 0 gives 2.9. Unit note: the model applies `noise_rpm` to the shaft rpm before pulse scaling `[VERIFIED: internal/model/plant.go:219-221]`, so the estimator works in true-rpm units (counts converted with the fan's ppr). Band it loosely (within 30 %, as FEATURES proposes).

### 7. Flat-objective rule for D-10 `[VERIFIED: scratch prototype]`

At the optimum with others fixed, evaluate the objective at ×0.5 and ×2 (taus), ±0.3 s (delay), ±0.03 (thresholds), and form `Δ = (obj(θ') − obj_min) / σ̂²` with `σ̂² = obj_min / N_windows`. Identifiable parameters gave Δ in the hundreds to tens of thousands (Arctic: tau_up 1067/2167, delay 292/538, coast 2445/3763). A hold fan gave exactly 0.0 for `coast_tau`. Proposed rule: a parameter is flat when `max(Δ_lo, Δ_hi) < 20` (≈ χ² 99.9 % for one degree of freedom is 10.8, doubled for margin) `[ASSUMED]`. Caveat: this one-at-a-time test is lenient (the stop-duty case that failed was not flat here), so the stop duty additionally needs the profile scan, and a threshold whose best candidate beats the next by less than 20 σ̂² is also reported `unobservable`.

### 8. Engine equivalence (SC2) is feasible with the existing harness `[VERIFIED: internal/engine/engine_test.go, engine.go]`

- The harness (`newHarness`, `h.setDuty`, `h.advanceTo`, recorder of emitted events) already drives the engine on `clock.Manual` and compares frames against `model.Step` references (`TestEngineAdvancesModelOnlyOnClockTicks`). `Manual.Advance` delivers each ticker tick one at a time with a blocking send, so a duty frame settled before an `Advance` applies to the next tick deterministically.
- The engine's observable per-tick outputs: `emitSample` every `sampleStep` of sim time with `Duty`, shaft `RPM` and `Tach` (the last gate reading, nil before the first gate) when connected `[VERIFIED: internal/engine/engine.go:585-603]`; `sendRPM` frames `float32(plant.Frame())` only when changed `[VERIFIED: engine.go:1301-1311]`. Compare the engine's sample events and port rpm frames to `replay.Run`'s trace: bit-identical is the right expectation because the same `Plant` methods run in the same order.
- **Cadence constants the replay must copy exactly** `[VERIFIED: internal/engine/engine.go:32-36]`: `tick         = 10 * time.Millisecond`, `rpmFrameStep = 50 * time.Millisecond`, `sampleStep = 100 * time.Millisecond`. The first `Frame` is drained at the first tick (10 ms), then at 10 ms + 50 ms·k (`nextRPM = simNow` at start; the existing test comment states "ticks at 10 ms + k*50 ms"), and the first sample is at 100 ms. A command applies to the first step that starts at or after it. Share the constants by exporting them from `model` (the engine's unexported names become aliases) rather than copying `[ASSUMED: placement, Assumptions A9]`.
- Harness caveats: `TestMain` of the engine package points `SIL_FAN_DIR` at the v0.1.0 fixtures `[VERIFIED: internal/engine/main_test.go]`, so the equivalence test must build its `PortConfig` from a parsed schema 2 file (`fanlib.LoadFile` on `fans/arctic-p12-pwm-pst.toml`) or a literal like `tachPlug`, and `startEngine` does not set `Config.Seed` (0) so the replay must use seed 0 and port 1 (or the test sets both).
- New model surface needed: `Plant.Pulses() int64` (cumulative kept pulses: add a `total` field next to `Tach.pulses`, increment at the same line as `g.pulses += kept` `[VERIFIED: internal/model/plant.go:232]`). Without it neither the FakeBoard nor replay can write cumulative counts. Ideal-tach fans (`Tach.PPR == 0`) have no pulse count: `simulate` must refuse them with a clear `invalid_argument`.

### 9. D-16 exit-code conflict: recommended resolution

Facts `[VERIFIED: internal/apperr/apperr.go:12-16, codes.go]`: `ExitFailed = 1`, `ExitInfra  = 2`; the registry test allows only these two classes and requires every registered code to have a literal call site (`TestRegistryMatchesCallSites`, `TestRegistryClasses`). Precedent: invalid *content* is class 1 (`fan_toml_invalid`, `config_invalid`), unreadable *files* are class 2 (`run_file_unreadable`, `logs_unreadable`, `spec_unreadable`). `fail()` prints exactly one JSON value on stdout (`{"error": ...}`) and one line on stderr `[VERIFIED: internal/cli/cli.go:326-335]`, so a command that returns an error cannot also print a verdict.

Recommendation (keeps the user's intent literally, no new exit class, no apperr test change):
- `tolerance_exceeded` = `ExitFailed` (1), already named in ARCHITECTURE.
- Bad or unknown recording (malformed line, unknown `rec_schema`) = a new code `recording_invalid` registered as **`ExitInfra` (2)**, which is the user's choice; unreadable file = `recording_unreadable` also 2. Document the deviation from the `fan_toml_invalid` precedent in the code comment of the registry (one sentence) so the registry stays the single source of truth.
- Plan/tolerance TOML errors and bad arguments stay class 1 (`invalid_argument`, or `plan_invalid`/`tolerance_invalid` if the planner wants a code per file), matching `fan_toml_invalid`.
- Verdict-on-failure shape: add a small sentinel in `internal/cli` (for example `resultError{err *apperr.Error}`): when `kctx.Run()` returns it and `env.result` is set, `Execute` writes `env.result` (the verdict, `pass:false`) to stdout, prints the one-line `sil: tolerance_exceeded: ...` on stderr and returns the class exit. stdout still carries exactly one JSON value. Alternative without touching `Execute`: nest the verdict in `error.detail.verdict` (stdout `{"error": {..., "detail": {"verdict": ...}}}`), which changes the failure shape that D-16 states. Prefer the sentinel.
- Add a test that a failing verify exits 1 with `pass:false` on stdout and a corrupt recording exits 2 with `{"error":{"code":"recording_invalid"}}`.

### 10. fanlib additions the phase needs `[VERIFIED: internal/fanlib/fanlib.go, v2.go]`

- **No loader by path exists** (`Load(id)` only; `loadFrom` is unexported). Add `LoadFile(path)` (opens a path, same 64 KiB cap, label = the path) and `Parse(file string, data []byte)` for tests and the writer round trip.
- **No writer exists.** Add `Marshal(p model.Params) ([]byte, error)` using `text/template` (comments, units, provenance block). Schema 2 constraints the writer must satisfy, all enforced by `validateV2`: required keys `name`, `stop.duty`, `start.duty`, `start.delay_s`, the three `dynamics.*_s` (**`coast_tau_s` has no fallback**), `curve.up.{duty,rpm}`, a `[provenance]` table; every present value needs exactly one provenance entry and an entry for an absent value is rejected ("provenance entry ... names no value of this file"). `start.duty >= stop.duty`; curve rpm non-decreasing, duty strictly increasing, 2 to 64 points; `stop.duty = 0` requires the first `curve.up` point at duty 0 with rpm > 0.
- **Consequence for `unobservable` in the file:** an unobservable value must still carry a number. Required scalars (`start.*`, `dynamics.*`, `tach.ppr`) keep the base/template value with provenance `unobservable`. The optional `[datasheet]` table cannot hold a placeholder honestly: **without `--base`, omit `[datasheet]` entirely** (airflow shows null in status because `Outputs()` returns `ok=false` when `Datasheet == nil` `[VERIFIED: internal/model/derive.go:31-36]`) and list airflow/power/ref_rpm as unobservable in the fit JSON and the report only. Flag as Assumptions A4.
- **Round trip (D-12):** `Params` holds slices and a map, so it is not comparable with `==`. The test is `reflect.DeepEqual(Load(Marshal(p)), canonical(p))` plus byte idempotence `Marshal(Load(Marshal(p))) == Marshal(p)`, where `canonical` applies the loader's derivations (`MinRPM` = min over curves, `MaxRPM` = max, `BelowMin = "hold"` iff `stop.duty == 0`, `Schema = 2`, `StartDelay = round(delay_s·1e9) ns`). Print floats with `strconv.FormatFloat(x, 'g', -1, 64)` so the value parses back exactly.
- **`[measured]`** (optional table of five non-empty strings: `date`, `board`, `esphome`, `recording_sha256`, `tolerance`; only `tolerance` takes a provenance entry `[VERIFIED: internal/fanlib/v2.go:106-114]`). The repo has no wall clock to stamp a date (`time.Now` is banned outside `internal/clock`, which exposes only elapsed time `[VERIFIED: internal/clock/clock.go:49-52]`): take `date` from the recording header (a string the caller supplies; the simulate verb writes a fixed `synthetic`). Recommend writing `[measured]` with the recording identity and `tolerance = "unverified"`; see Open Question 3.

### 11. Library-write guard (D-09)

The shipped `fans/` directory exists only as an embedded FS at runtime `[VERIFIED: fans/embed.go]`, so "inside the shipped fans/" means the repo checkout path. Resolve with symlinks evaluated (`filepath.EvalSymlinks` of the deepest existing ancestor of `--out`, then re-join) and refuse when the resolved path is inside (a) `SIL_FAN_DIR` when set `[VERIFIED: internal/fanlib/fanlib.go:38]`, or (b) a directory named `fans` that contains `embed.go` found by walking up from the process working directory and from the out path. Use `filepath.Rel` and reject results not starting with `..`. Test with a symlink pointing into the library and with a not-yet-existing out file. `--force-library` bypasses it and is reported in the JSON result.

## Plans (starting values, prototype-validated)

Plan = a flat list of segments `{role, duty, dwell_s, group}`; the header carries the resolved list, so old recordings never depend on the built-in plan code (D-02). Roles: `rest`, `ramp_up`, `sweep_up`, `sweep_down`, `step`, `start`, `stop`, `lead`, `repeat`. Durations are device-time seconds. Totals below are what the prototype ran.

**`default` (fit), 100 segments, 1175 s:**
rest 0 for 20 s; **ramp_up** duty 0.02 to 0.30 by 0.01, 6 s each (the start threshold); top 1.0 for 20 s; **sweep_down** 0.9, 0.8, 0.7, 0.6, 0.5, 0.4, 0.3 at 15 s then 0.20, 0.15, 0.10 at **30 s**; rest 0 for 60 s (coast to rest); **sweep_up** 0.10, 0.15, 0.2, 0.3 ... 0.9, 1.0 at 15 s; **step** sequence 0.3, 0.7, 0.4, 0.9, 0.5, 0.2, 0.6, 0.3 at 15 s; **ramp_down** 0.30 to 0 by 0.01, **6 s** each (the stop threshold); rest 0 for 60 s; **start** 1.0 for 25 s then **stop** 0 for 70 s; lead 0.5 for 20 s; repeat block `[0.9 for 15 s, 0.5 for 15 s]` twice. Recommendation from Finding 4: make it three passes.

**`holdout` (verify), 95 segments, 1075 s:** same structure with different values: ramp_up 0.03 to 0.28 by 0.01 (6 s); top 0.95; sweep_down 0.85, 0.75 ... 0.25, 0.18, 0.12; sweep_up 0.12, 0.18, 0.25, 0.35 ... 0.95; unseen mix `(0.45,12) (0.8,9) (0.22,14) (0.6,10) (1.0,8) (0.35,16) (0.7,11) (0.15,18) (0.5,12) (0.30,15)`; ramp_down 0.28 to 0; start 0.8 for 25 s, stop 0 for 70 s; lead 0.4 for 20 s; repeat `[0.75 for 15 s, 0.4 for 15 s]` twice.

Design rules the prototype exposed:
- **Dwells at or below the unknown stop duty must be long** (30 s) or the stop duty goes flat; ramp dwell 6 s, not 3 s, for the same reason and for delay accuracy (delay max error 0.17 s to 0.10 s on Arctic).
- **Use ramp-step tails to fill the low end of both curves:** the lowest running dwell can sit well above the start/stop duty, so the curve between threshold and first dwell is otherwise a flat extrapolation (fan2 error 390 rpm at its start duty until fixed). Add tails (last 3 s) of ramp steps strictly between threshold + one step and the first sweep point; skip the ramp step that contains the start (spin-up unsettled). This is "one point per dwell" in spirit (D-11: no fixed grid) but the executor should confirm with the user that ramp steps count as dwells (Assumptions A5).
- **Up curve below the start duty is not observable from rest** (a rising duty inside the stop/start band needs a running fan, and the plan always starts from rest): the fit leaves the up curve starting at the lowest running dwell and says so.
- The default plan is about 20 minutes of real fan time; acceptable for Phase 8, but dwell values are `[ASSUMED]` generic for unknown fans (tau up to 6 s needs 30 s for 99 %).

## FakeBoard and the `Board` seam

- Recommend the FakeBoard owns **virtual time** (a `time.Duration` it advances inside `Hold(ctx, d)` by stepping the plant on the engine tick and emitting a sample every period). The runner takes the `Board` and a `clock.Clock`; real boards use `clock.NewReal()`. Driving `clock.Manual` from non-test code is possible (`NewManual` has no build-tag guard `[VERIFIED: grep NewManual, only manual.go non-test]`; its doc says "constructed only in _test.go files") but needs a ticking goroutine per `Sleep`; virtual time gives the same determinism with no goroutines. CONTEXT says "stepped on clock.Manual"; flag this as a small deviation (Assumptions A8). The engine equivalence test is where `clock.Manual` genuinely matters and it stays there.
- `Board` minimum: `SetDuty(ctx, duty) (t time.Duration, err)` returning the device time the duty was applied, and `Hold(ctx, d) ([]Sample, err)`. Phase 7's NativeBoard implements the same pair over the API.
- Defaults: port 1, seed from `--seed`, `model.NewPlant(params, port, seed)`. The default seed of a running `sil` is `lifecycle.DefaultSeed = 0x5EED` `[VERIFIED: internal/lifecycle/lifecycle.go:664]`; `simulate` requires an explicit `--seed` (D-01), so a recording is reproducible from its header.
- A synthetic recording from a plant at phase 0 has no phase offset against the noise-free replay; to exercise the unknown-phase case in tests, also verify with a different seed than the recording's (the noise realisation changes the pulse phase) and with a noise-0 fan.

## Recording format (proposal within D-02..D-06)

```
{"k":"hdr","rec_schema":1,"tool":"sil <ver>","board":"fake","port":1,"sample_ms":100,"board_ppr":2,"seed":1,"date":"synthetic","plan":{"name":"default","segments":[{"role":"rest","duty":0,"dwell_s":20}, ...]}}
{"k":"cmd","seq":0,"t_us":0,"duty":0}
{"k":"s","seq":1,"t_us":100000,"n":0}              // n = cumulative pulses; "r" = optional 1 s reading (rpm), present at gate edges
```
- One object per line, flat except `plan`; decode with `json.Decoder` `DisallowUnknownFields` (Go 1.27's v2-backed `encoding/json` also rejects duplicate keys, a free strictness gain `[CITED: .claude/CLAUDE.md Go 1.27 note]`). Refuse with `file:line: msg` (an `apperr` `recording_invalid` with `detail {file, line}`): unknown `rec_schema` ("rec_schema 2 is not supported; this sil reads 1"), unknown `k`, missing header or header not first, `seq` not consecutive, `t_us` decreasing, `n` decreasing (cumulative counts are monotone), `sample_ms` outside 10 to 10000, a cmd line without a following sample, an empty recording.
- Caps (T-04-06 style): line ≤ 1 MiB (the header carries the plan), file ≤ 64 MiB, samples ≤ 2,000,000, segments ≤ 2,000, plan total ≤ 4 h.
- `recording_sha256` is the sha256 of the raw file bytes computed by the reader (never stored in the file, which would be self-referential).
- Device times are `int64` microseconds to match the bus (`t` microseconds) and the Phase 7 firmware stamps. Cmd lines map to plan segments by order; the cmd `t_us` is the segment's real window, so irregular real timing needs no plan arithmetic.
- No `faults` field: replays run fault-free (Phase 5 note); a future fault timeline needs a `rec_schema` bump.

## Report (ANLZ-06)

- Read the vendored files with `fs.ReadFile(ui.FS(), "vendor/uPlot.iife.min.js")` and `"vendor/uPlot.min.css"` `[VERIFIED: ui/embed.go; ui/web/vendor listing]`. The JS starts with the banner `/*! https://github.com/leeoniya/uPlot (v1.6.32) */`, the only `http` occurrence in the two files `[VERIFIED: grep]`. SC5 says no `http(s)://` reference, so **strip that one leading banner comment when inlining** and put a plain `uPlot 1.6.32, MIT` line plus the text of `LICENSE.uplot` (no URL, `grep -c http` = 0 `[VERIFIED]`) in an HTML comment. Then the test is the plain `strings.Contains(html, "http://") || "https://"` check with no allow-list. The vendored files stay byte-pinned by `TestVendorHashes`.
- Data: one `<script type="application/json">` block generated with `encoding/json` (escapes `<>&`), round floats to a fixed precision (for example 1 decimal rpm, 3 decimals s) so output is stable. Decimate with min/max buckets only above about 5,000 points per series (a 1175 s recording at 100 ms has 11,750 samples, so 2 to 3 samples per bucket).
- Reproducibility (D-21): no time, no host name; iterate slices not maps; `html/template` with a fixed template; golden file test with `-update` flag pattern. The `sil` version has no existing source (no ldflags, no `ReadBuildInfo` use `[VERIFIED: grep]`): pass it into the report as an input (tests pass a constant); production uses `runtime/debug.ReadBuildInfo`.
- Plots: sweep up and down (rpm vs duty, measured points vs model curve), steps (time series, measured vs replay), start/stop (time series), each with a residual strip below; tables for parameters, base-vs-fitted ("assumed tau_up 1.0 → measured 1.7"), unobservable list with reasons, verdict metrics.
- Offline browser check: a `sil_ui`-tagged test in `uitest` using `cdptest.Launch` with `Offline: true`: open `file://`, wait for the uPlot canvases, assert `Page.Requests()` has no network request and `ConsoleErrors()` is empty. Chrome is not part of `make check`; the cheap checks in `make check` are the string scan, the golden file and a structural check (the JSON block parses, every plot id present).
- Escape every file-derived string (fan name, source texts) with `html/template`; fan names can contain `<`.

## Common Pitfalls

### Pitfall 1: A repeat block whose passes start in different states
**What goes wrong:** Pass 1 begins after the stop test, pass 2 after pass 1, so the "repeatability" contains a transient; RMS repeatability came out 44 rpm vs 24 rpm true.
**How to avoid:** a lead-in dwell at the repeat duty so both passes start steady; compare passes pairwise after that.
**Warning signs:** repeatability larger than the model-vs-measured RMS of a correct fit.

### Pitfall 2: Counting a decaying coast as a steady point
**What goes wrong:** A dwell below the stop duty still decays; its tail becomes a bogus curve point and the stop duty goes unidentifiable (flat 0.01 to 0.14).
**How to avoid:** rebuild the curve per stop candidate; long low-end dwells; flatness test; report `unobservable`.

### Pitfall 3: First-passage or "last N pulses" detectors for stop/start
**What goes wrong:** noise dips make first-passage detectors early; the model's non-negative noise term makes tail-count detectors late (8 s bias on fan2 even for the true fan).
**How to avoid:** use the start latency on monotone counts, and windowed RMS over the ramp windows for thresholds.

### Pitfall 4: Per-point limits alone
**What goes wrong:** up/down swap is 4 to 6 % (≈ 40 rpm) at the mid duties, about 3σ per point; any per-point limit that avoids false failures passes it.
**How to avoid:** aggregate signed bias per direction as a metric.

### Pitfall 5: Thresholds placed exactly on a holdout dwell
**What goes wrong:** the fitted start duty is quantised to the ramp step; a holdout dwell at the fan's start duty then flips between started and not started.
**How to avoid:** exclude steady points within 0.03 duty of the thresholds from per-point metrics and cover them with the ramp RMS metrics.

### Pitfall 6: Under-powered SNR fan chosen as the "different" fan
**What goes wrong:** a slow, noisy ppr 2 fan makes the stop duty and delay unidentifiable and the recovery test flaky.
**How to avoid:** pick a different fan with higher pulse rate (ppr 4, noise 25, coast 8 s, delay 0.9 s, start 0.18, stop 0.12 recovered everything) and keep the noisy one only as a control that must come out `unobservable` or within band.

### Pitfall 7: `-race` test time
**What goes wrong:** `make test` runs `go test -race -count=1 ./...`; a fit costs about 3 s under race, so 3 fans × 20 seeds is minutes.
**How to avoid:** default test uses 4 seeds × 2 fans (about 25 s race); a `SIL_ANALYZE_SEEDS` env var or a long build tag widens it for the calibration run.

### Pitfall 8: Nondeterministic output in the report or the fit result
**How to avoid:** sorted slices, fixed float formatting, no `time` import in `analyze/*` (the wall-clock lint scans every `.go` file except `testdata` and `prototype` `[VERIFIED: internal/lint/wallclock_test.go:225]`). The global-rand lint applies only under `internal/model`, but analyze code needs no randomness at all.

## Code Examples

### Verdict on failure with exactly one JSON value on stdout
```go
// Source: design for internal/cli (Execute shape read from internal/cli/cli.go:236-285, fail():326-335)
type resultError struct{ err *apperr.Error }

func (e *resultError) Error() string { return e.err.Error() }
func (e *resultError) Unwrap() error { return e.err }

// in Execute, replacing `if err := kctx.Run(); err != nil { return fail(...) }`:
if err := kctx.Run(); err != nil {
	var re *resultError
	if errors.As(err, &re) && env.result != nil {
		_ = writeJSON(stdout, env.result)
		fmt.Fprintf(stderr, "sil: %s: %s\n", re.err.Code, re.err.Message)
		return apperr.ExitCode(re.err)
	}
	return fail(stdout, stderr, err)
}
```

### Recovery test skeleton (what the plan should assert)
```go
// Source: derived from the prototype; names are proposals.
for _, fan := range []model.Params{arcticFixture(), fan2Fixture()} {
	for seed := uint64(1); seed <= 4; seed++ {
		rec := simulate(t, fan, defaultPlan(), seed)
		got := fit.Run(rec, fit.Options{PPR: fan.Tach.PPR})
		assertCurveWithin(t, got, fan, 30 /*rpm*/, 0.03)
		assertTauWithin(t, got.TauUp, fan.TauUp, 0.15) // and TauDown, CoastTau
		assertDelayWithin(t, got.Delay, fan.StartDelay, band)       // see Assumptions A1
		assertDutyWithin(t, got.StartDuty, fan.StartDuty, 0.01)     // exact at ramp resolution
		assertStopDutyOrUnobservable(t, got, fan.MinDuty, 0.02)
	}
}
```

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|--------------|--------|
| Compare 1 s rpm series from a sim sensor and a board | Compare cumulative counts through one estimator | This milestone (PITFALLS 17/18) | Quantisation is common-mode; window phase offset 0 by construction |
| LM fitting of closed-form step responses | Nelder-Mead through the model's own `replay.Run` | STACK.md decision | The same code path as the acceptance criterion; confirmed robust here |
| Free-form fit of the whole curve | Dwell-tail points + PAV isotonic | D-11 | Monotone by construction; thresholds handled separately |

**Deprecated/outdated:** none for this phase. Note `internal/clock.Manual`'s doc says "constructed only in _test.go files", so non-test code should avoid it.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | D-22's "start delay within one sample period" should be relaxed to about 2 sample periods (0.2 s) or stated as a statistical band; the prototype met 0.1 s only on the high-signal fan | Findings 1, 6 | A strict 0.1 s band makes the recovery test flaky on Arctic (max 0.10 to 0.17 s) |
| A2 | The "deliberately different fan" should be ppr 4, noise 25, coast 8 s, delay 0.9 s, start 0.18, stop 0.12 (fan2 of the prototype), not the noisy ppr-2 `slow` fan | Findings 1, 6 | Test fan chosen with low SNR makes the stop duty unrecoverable and the D-22 stop band fail |
| A3 | Add `steady_bias_up/down` and `start_latency` metrics beyond the D-14 list so D-17 is met | Finding 4 | Without them up/down swap and delay +1 s pass verify on realistic noise |
| A4 | Without `--base`, omit `[datasheet]` (not write placeholder numbers) because provenance cannot name an absent value and airflow/power need positive numbers | Finding 10 | If the user wants `unobservable` entries in the file itself, the writer needs placeholder values with a clear marker |
| A5 | Ramp-step tails (last 3 s) count as "plan dwell points" for D-11, to fill the low end of both curves | Plans | Without them the lowest curve segment is a flat extrapolation (390 rpm error seen) |
| A6 | `recording_invalid` registered as `ExitInfra (2)` (user's stated intent) although invalid content is class 1 elsewhere (`fan_toml_invalid`) | Finding 9 | A reviewer may call it inconsistent; the alternative is class 1 for both and distinguishing by `code` |
| A7 | The numeric `DefaultTolerance` values in Finding 4 and the flat-objective threshold 20σ̂² are starting points tuned on synthetic data; they must be re-tuned by the calibration test | Findings 4, 7 | Shipping them untuned yields false failures on some fans (fan2 17/20) |
| A8 | The FakeBoard uses its own virtual time rather than a `clock.Manual`-driven goroutine; `clock.Manual` stays in the engine equivalence test | FakeBoard | CONTEXT says "stepped on clock.Manual"; a reviewer may expect Manual |
| A9 | Cadence constants are exported from `internal/model` (engine aliases them) rather than from `replay` | Finding 8 | Either works; wrong placement only costs an import move |
| A10 | `noise_rpm` is estimated in true-rpm units as window sd minus `q²/6`, banded within 30 % | Finding 6 | The model's noise acts before ppr scaling, so a ppr-4 fan over-estimates by about 20 % |
| A11 | Strip the uPlot banner comment when inlining so `report.html` has no `http` substring | Report | If the user prefers byte-identical inlining, the test needs an exact-string allow-list instead |
| A12 | Kong names the field `FanAnalyze` as the verb `fan-analyze` | Standard Stack | A `name:"fan-analyze"` tag fixes it if not |

## Open Questions (RESOLVED)

1. **Start delay band (D-22)** — RESOLVED: D-23 (0.2 s band), D-29 (threshold-adjacent curve band)
   - What we know: 0.1 s is met by fan2 (max 0.078 s) and borderline on Arctic (0.10 to 0.17 s depending on plan); a longer ramp dwell helped.
   - What's unclear: whether the user wants the band relaxed or the plan lengthened (more from-rest starts).
   - Recommendation: band of 0.2 s (2 sample periods); ask in plan-check.
2. **Which "different fan" to ship as a fixture (D-22)** — RESOLVED: D-25 (fan2; Noctua as never-stops fixture)
   - Recommendation: fan2 (A2) as a `testdata` TOML under `testdata/fans-v2/` style, plus a hold-type fan (never stops) as a third fixture whose unobservable marking is asserted.
3. **`[measured]` content at fit time** — RESOLVED: plan 06-04 OQ3 (`[measured]` with tolerance = "unverified"), D-27
   - What we know: the table is optional; `tolerance` needs a provenance entry; there is no wall-clock date source.
   - Recommendation: write `[measured]` with `date` from the recording header (`synthetic` for simulate), `board`, `esphome`, `recording_sha256`, and `tolerance = "unverified"` with provenance `assumed`; Phase 7/8 decide how a real date is supplied.
4. **Repeat block passes** — RESOLVED: plan 06-01 OQ4 (three-pass repeat block)
   - Recommendation: three passes (6 pairs) in the `holdout` plan to make `k × r` meaningful; costs 30 s.
5. **Real-fan model misfit** — RESOLVED: D-19 residual strips; real-fan misfit is a Phase 7/8 concern
   - What we know: the model has one tau per direction and an exponential coast; real fans may not (STATE Phase 8 concern).
   - Recommendation: report residual strips (D-19) are the instrument; no action in Phase 6.

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| Go toolchain | everything | ✓ | go1.27.3 linux/amd64 | — |
| google-chrome | offline report check (`sil_ui` tests) | ✓ | `/usr/bin/google-chrome` | skip the browser test (not in `make check`) |
| gofmt / vet | `make check` | ✓ (ships with Go) | — | — |
| Docker, ESPHome image | not needed in this phase | n/a | — | — |
| Hardware | not needed (offline phase) | n/a | — | — |

**Missing dependencies with no fallback:** none. **Missing with fallback:** none.

## Validation Architecture

> `workflow.nyquist_validation` is `false` in `.planning/config.json`; this section is included because the orchestrator asked for it explicitly.

### Test Framework
| Property | Value |
|----------|-------|
| Framework | Go `testing` (stdlib only; `testify` is banned by project stack), Go 1.27.3 |
| Config file | none (`go.mod`, `Makefile` targets) |
| Quick run command | `go test -count=1 ./internal/replay/ ./internal/analyze/... ./internal/fanlib/ ./internal/apperr/` |
| Per-package under race | `make test-pkg PKG=./internal/analyze/fit RUN=.` |
| Full suite command | `make check` (`fmt-check`, `vet`, `go test -race -count=1 ./...`, `test-cpp`) |
| Browser (not in check) | `go test -tags sil_ui -run Report ./uitest/` (needs Chrome) |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| ANLZ-02 | Writer then reader round trip; unknown `rec_schema`, malformed line, non-monotone `n`, cap violations refused with `file:line`; sha256 of bytes | unit | `go test ./internal/analyze/recording/` | ❌ Wave 0 |
| ANLZ-02 | FakeBoard recording is byte-identical for the same seed and plan; a different seed differs | unit | `go test ./internal/analyze/measure/` | ❌ Wave 0 |
| ANLZ-03 | `replay.Run` trace equals the engine's sample events and `port1.rpm` frames on `clock.Manual`, script with duty changes at 100 ms boundaries | integration | `go test -race -run Replay ./internal/engine/` | ❌ Wave 0 |
| ANLZ-03 | replay is deterministic and tick-timing independent for the pulse count (10 ms vs 100 ms differ by at most 1 pulse) | unit | `go test ./internal/replay/` | ❌ Wave 0 |
| ANLZ-04 | Recovery over seeds × 2 fans within bands (D-22); hold fan marks coast/start/stop `unobservable`; `Load(Marshal(p))` canonical equality and byte idempotence; out-path guard (library, `SIL_FAN_DIR`, symlink) | unit | `go test ./internal/analyze/fit/ ./internal/fanlib/` | ❌ Wave 0 |
| ANLZ-04 | `fit` verb refuses an out path inside the library unless `--force-library`; writes JSON warnings (ref_rpm ratio > 1.5) | CLI | `go test ./internal/cli/ -run FanAnalyzeFit` | ❌ Wave 0 |
| ANLZ-05 | Correct fit passes on ≥ 20 seeds × 3 fans; five D-17 mutants fail on all; noise-0 fan passes (floor dominates); failing verify exits 1 with `pass:false` on stdout; corrupt recording exits 2 | unit + CLI | `go test ./internal/analyze/compare/ ./internal/cli/ -run FanAnalyzeVerify` | ❌ Wave 0 |
| ANLZ-05 | Same estimator on both series: quantisation alone never fails (noise-0 fan with true parameters) | unit | `go test ./internal/analyze/estimate/` | ❌ Wave 0 |
| ANLZ-06 | Golden `report.html` bytes; no `http://`/`https://` substring; JSON block parses; inlined uPlot present; report without holdout says "no verdict" | unit | `go test ./internal/analyze/report/` | ❌ Wave 0 |
| ANLZ-06 | Opens offline in headless Chrome: no network requests, no console errors, canvases present | browser | `go test -tags sil_ui -run Report ./uitest/` | ❌ Wave 0 |
| (support) | `Plant.Pulses()` equals the sum of drained frame pulses; ideal-tach fan refused by simulate | unit | `go test ./internal/model/` | ❌ Wave 0 |
| (support) | Registry: new codes have call sites; `tolerance_exceeded` 1, `recording_invalid` 2 | unit | `go test ./internal/apperr/` | existing test, new rows |

### Sampling Rate
- **Per task commit:** the quick run command for the touched package (each under 30 s; fit tests about 25 s under `-race` at 4 seeds × 2 fans).
- **Per wave merge:** `go test -race -count=1 ./internal/... ` plus `make vet fmt-check`.
- **Phase gate:** `make check` green, plus the `sil_ui` report test once.

### Wave 0 Gaps
- [ ] `internal/replay/replay_test.go` and the engine equivalence test in `internal/engine/` (SC2) — first, it fixes the shared constants.
- [ ] Fixtures: `testdata/fans-v2/analyze-fan2.toml` (ppr 4 fan), a hold-type fan, a noise-0 Arctic variant; golden file for the report.
- [ ] `internal/analyze/{recording,measure,estimate,fit,compare,report}` test files.
- [ ] A calibration test (env-widened seed count) that prints margins for the tuning loop of `DefaultTolerance`.
- [ ] No framework install needed.

## Security Domain

### Applicable ASVS Categories (level 1, `security_enforcement` enabled)

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | no | — (no network, no accounts) |
| V3 Session Management | no | — |
| V4 Access Control | yes (filesystem) | Library-write guard (D-09): symlink-resolved path policy, `--force-library` explicit |
| V5 Input Validation | yes | Strict decoders with `DisallowUnknownFields`; size and count caps; finite-number and range checks on recordings, plan and tolerance TOML; located errors |
| V6 Cryptography | no | sha256 from `crypto/sha256` for identity only (not a security control) |
| V12 Files and Resources | yes | Read caps; refuse non-regular files; write the output with a temp file then rename in the same directory |
| V14 Configuration | n/a | no secrets involved |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Oversized or hostile NDJSON (huge line, millions of samples) | Denial of service | Line, file, sample and segment caps before allocation; bounded `bufio` buffer |
| Path traversal / symlink into the shipped library or `SIL_FAN_DIR` | Tampering | `EvalSymlinks` of the deepest existing ancestor, `filepath.Rel` check, refuse unless `--force-library` |
| HTML/script injection through fan name, sources or plan names in `report.html` | Tampering, Information disclosure | `html/template` auto-escaping; JSON via `encoding/json` (escapes `<>&`) in a `application/json` script; no `innerHTML` in the report script (matches the page's banned-DOM lint) |
| Control characters from file text echoed to a terminal | Tampering | Reuse the fan loader's control-character rejection for any string that becomes TOML or terminal output (`hasControl` pattern) |
| NaN/Inf or extreme numbers in recordings or tolerance files poisoning the fit | Denial of service | Finite and range checks; objective returns a large constant for out-of-range parameters |
| Partial output on failure leaving a half-written `fan.toml` that later loads | Tampering | Write to a temp file, validate by `fanlib.Parse`, then rename; never write the library |

## Project Constraints (from CLAUDE.md)

From `/home/claude/esphome-sil/.claude/CLAUDE.md` and `/home/claude/CLAUDE.md`:
- Tech stack: simulator, CLI and web server in Go (single static binary, embedded UI); no Python in the simulator. `CGO_ENABLED=0` build.
- Locality: everything on own hardware and code; no network at runtime. Web UI has no build step and no external CDN; vendored plot library (uPlot).
- Stdlib `testing` (and `testing/synctest`), no `testify`, no Gin/Echo/Viper/Cobra; `kong` for the CLI.
- `log/slog` to stderr only; stdout is reserved for the CLI's JSON result.
- Go 1.27 `encoding/json` is v2-backed (stricter on duplicate keys and invalid UTF-8); do not set `GOEXPERIMENT=nojsonv2`.
- Strict TOML via go-toml v2 `DisallowUnknownFields` with located errors (existing convention).
- Branch model `claude/main` ← `claude/feature-*`, commits end with the attribution lines of the session; do not edit files outside a GSD workflow.
- Wall-clock lint: no `time.Now`, `time.Since`, stdlib timeouts outside `internal/clock`; global-rand lint under `internal/model`.
- ESPHome pinned 2026.10.1 (not touched by this phase).

## Sources

### Primary (HIGH confidence)
- Code read this session: `internal/model/{plant,fan,tach,noise,curve,derive}.go`, `internal/engine/{engine.go, engine_test.go, tach_test.go, main_test.go}`, `internal/clock/{clock,manual}.go`, `internal/fanlib/{fanlib,v2}.go`, `internal/apperr/{apperr,codes,codes_test}.go`, `internal/cli/cli.go`, `internal/lint/wallclock_test.go`, `ui/embed.go`, `ui/web/vendor/VENDOR.md`, `ui/ui_test.go`, `internal/cdptest/cdptest.go`, `fans/*.toml`, `Makefile`
- Planning docs: `06-CONTEXT.md`, `REQUIREMENTS.md`, `STATE.md`, `ROADMAP.md` (Phase 6), `.planning/research/{ARCHITECTURE,FEATURES,PITFALLS,STACK}.md`
- Scratch prototype (outside the repo, not committed): `/tmp/claude-1002/-home-claude-esphome-sil/1b5b4b01-94ea-401b-880c-def165173687/scratchpad/proto/` — copy of `internal/model` plus `Pulses()`, default and holdout plan builders, estimator, fit pipeline, verify metrics, mutants and calibration runs. All numbers in "Verified Findings" were produced by running it.

### Secondary (MEDIUM confidence)
- Milestone research proposals (FEATURES §3 tolerance table, ARCHITECTURE §9) used as starting points and revised by the prototype.

### Tertiary (LOW confidence)
- Real-fan behaviour assumptions (tau and noise magnitudes) are the shipped `assumed` values; no measurement exists until Phase 8.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — nothing new; every dependency already in the repo.
- Architecture: HIGH — integration points read from source; engine equivalence checked against the existing harness structure (the test itself is not yet written).
- Identifiability, optimiser, tolerance numbers: MEDIUM — observed on synthetic fans with the model's own noise (12 to 20 seeds, 3 fans); real fans may differ (Phase 8).
- Pitfalls: HIGH for those reproduced in the prototype, MEDIUM for the rest.

**Research date:** 2026-11-12
**Valid until:** 2026-12-12 (stable internals; revisit if `model.Plant` tach semantics or the engine cadence constants change)
