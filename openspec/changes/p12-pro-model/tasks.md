# Tasks

CAL below means `analyze/calibration/arctic-p12-pro-pst-ln`. Bench commands load `${XDG_CONFIG_HOME:-$HOME/.config}/sil/bench.env` and never print the device address or key. Bench recordings longer than 10 min run in the background.

## 1. Preconditions

- [x] 1.1 Confirm `meter-idle-zero` is applied: its tasks are done or it is archived, the fan is still, and `ps` shows no holder. Verify: 0 established connections to port 6053.

## 2. Compressed recordings

- [x] 2.1 Teach the recording reader in `internal/analyze/recording` to detect the gzip magic bytes and decompress transparently. The size caps apply to the decompressed stream. Verify: a test reads the same recording as `.ndjson` and as `gzip -n -9` `.ndjson.gz` and gets equal results, and an `fit`, `verify` and `report` round trip on the gz copy of r1 gives byte-identical output; `go test ./internal/analyze/... ./internal/cli/` passes.

## 3. Report graphs and table

- [x] 3.1 Add the steady-curve plot (spec `fan-report`, "Steady curve graph"), including the note for recordings without sweeps. Verify: a test checks the plot data (points per direction, both model curves) on the golden input; `go test ./internal/analyze/report/` passes after a reviewed `-update` of the golden file.
- [x] 3.2 Add the superimposed-step plot with the left-out rule (spec "Superimposed step graph"). Verify: a test checks the normalisation (start about 0, end about 1) and the left-out rule.
- [x] 3.3 Add the response-time plot from the same step set (spec "Response time graph"). Verify: a test on a synthetic recording of a one-lag fan shows t50 and t90 independent of step size within 0.3 s.
- [x] 3.4 Add the worst-segments table (spec "Worst segments table"). Verify: a test checks the ranking and the 10-row cap.
- [x] 3.5 Check offline rendering: generate a report from `testdata/real/arctic-p12-pro-cal-default-r1.ndjson` with `CAL/fit-r1.toml` and open it in headless Chrome as the UI tests do. Verify: all new sections render with data, the console has no errors, and no `http(s)://` resource reference is in the file.

## 4. Plans and dry run

- [x] 4.1 Write `CAL/gen-plan-rich.go` (`//go:build ignore`, no clock) that writes plan `cal-rich` for a seed, as design.md decision 1 describes. The seed and generator commit go in the plan's header comment. Generate `CAL/plan-rich-c1.toml` (seed 1) and `CAL/plan-rich-c2.toml` (seed 2). Verify: a test next to `TestCalibrationPlansDeriveFromBuiltins` loads both and checks the spec `fan-calibration` "Rich calibration plan" scenarios (structure, limits, identical non-random parts), and re-running the generator gives byte-identical files.
- [x] 4.2 Dry run each plan offline:

  ```
  sil fan-analyze simulate --seed 1 --plan CAL/plan-rich-c1.toml CAL/fit-r1.toml --out reports/p12/sim-c1.ndjson
  ```

  Then run `fit`, `verify` and `report` on the result. If a verb refuses the short random `step` dwells or the repeated `start`/`stop` segments, apply the fallback in design.md decision 1 (role `random`, or starts and stops as `step` to 0) and repeat. Verify: all four verbs exit 0 or 1 (a verdict, not an error), the fit of the simulated recording recovers `fit-r1.toml`'s curve within 20 rpm, and the report renders.

## 5. Round 0: baseline

- [x] 5.1 Build the campaign tool: `make build && mkdir -p reports/p12 && cp bin/sil reports/p12/sil && git rev-parse HEAD > reports/p12/sil.commit`. Rebuild only when a round changes model or fit code, and note the commit in `ROUNDS.md`. Verify: `reports/p12/sil fan-analyze --help` runs.
- [x] 5.2 Create `CAL/ROUNDS.md`: the rules from design.md decisions 3 and 4, and a table with the columns round, change, fit recording, in-sample rms, c2 rms, hold-out rms, score, r1–r3 rms, kept?, tool commit. Score `fit-r1.toml` on the hold-out now and on c2 once it exists (task 6.2). Verify: the hold-out value is 60.5 rpm (± rounding), matching 08-FINDINGS.
- [x] 5.3 Generate the round 0 report on r1 into `reports/p12/round0/`. Verify: the steady graph shows the up/down gap, and the step and response-time graphs show the model's response starting faster and ending slower than measured.

## 6. Round 1: rich data

- [x] 6.1 Record c1 on the bench:

  ```
  reports/p12/sil fan-analyze run --device "$SIL_BENCH_DEVICE" --port 1 --plan CAL/plan-rich-c1.toml --base CAL/base.toml --out reports/p12/cal-rich-c1.ndjson
  ```

  Commit it as `testdata/real/arctic-p12-pro-cal-rich-c1.ndjson.gz` (`gzip -n -9`) with its README paragraph and sha256 line, before any fit. Verify: exit 0, and `TestRealFixturesScrubbed` passes with the bench env loaded (extended to `.gz` if it reads only `.ndjson`).
- [x] 6.2 Record and commit c2 the same way with `plan-rich-c2.toml`. Complete row 0 with the c2 value. Verify: as in 6.1, and row 0 has a score.
- [x] 6.3 Fit c1 into `CAL/fit-c1-r1.toml` with `CAL/base.toml`, score it (c2 and the hold-out) and generate its report. Also fit c2 and score it on c1 for the parameter spread. Write row 1 and apply the keep rule. Note the drift check: repeat block of c1 and c2 against r1–r3. Verify: row 1 is complete, the curves have at most 64 points, and the report's steady graph shows up and down coinciding above about 0.3 duty (or row 1 says they do not).

## 7. Round 2: second lag

- [x] 7.1 Write row 2's change and evidence (superimposed-step and response-time graphs of round 1) into `ROUNDS.md` before coding. Skip round 2 if the stop rule fired. Verify: the entry exists before the first code commit of the round.
- [x] 7.2 Add the optional `dynamics.tau2_s` to `internal/model` (a second first-order lag in series for a running fan; closed-form response and pulse integral for distinct taus and the equal-tau limit; absent or 0 means one lag) and to `internal/fanlib` (parse, marshal, provenance). Verify:
  - unit tests of the closed form against a fine numeric integration within 0.1 rpm;
  - the equal-tau limit is continuous;
  - `fan_v010_test.go`, the synthetic Arctic and the Noctua replays are unchanged;
  - `go test ./internal/model/ ./internal/fanlib/` passes.
- [x] 7.3 Fit `tau2_s` with the other dynamics in `internal/analyze/fit` (one more Nelder–Mead coordinate in log space, bounded 0.05–10 s). Verify: a synthetic recovery test (`simulate` a two-lag fan on `plan-rich-c1.toml`, then fit) recovers both taus within 15 %, and `go test ./internal/analyze/fit/` passes.
- [x] 7.4 Rebuild `reports/p12/sil` (5.1), fit c1 into `CAL/fit-c1-r2.toml`, score it, report it and write row 2. If the change is reverted, revert 7.2 and 7.3 in code as well. Verify: row 2 is complete and `make check` passes.

## 8. Round 3

- [x] 8.1 (The stop rule fired in round 2; run anyway at the maintainer's request on 2026-12-08, entry ef29ee3.) Choose round 3's single change from the round 2 graphs and the worst-segments table (candidate: a lag that grows at low speed) and write it with the evidence into `ROUNDS.md` before implementing it. Skip if the stop rule fired. Verify: the entry exists before the first code commit of the round.
- [x] 8.2 (Reverted: k fitted 0.008, and k = 0 scores better; see `ROUNDS.md` round 3 result.) Implement, test (the same rules as 7.2 and 7.3: optional, existing files unchanged, synthetic recovery), fit, score and report it, and write row 3. Revert on no improvement. Verify: row 3 is complete and `make check` passes.

## 9. Promotion

- [x] 9.1 Apply `.planning/phases/08-arctic-p12-calibration/08-03-WIP.patch` (the working tree may already hold it; check `git diff` first). Finish its remaining work: every test that runs a fan names its own instead of `fanlib.DefaultFan`. Verify: `make check` and `make e2e` pass with the default still the plain P12.
- [x] 9.2 In one commit:
  - copy the best fit to `fans/arctic-p12-pro-pst-ln.toml`, with name "ARCTIC P12 Pro PST LN", the ACFAN00343A source, and `[measured] tolerance` naming the score and `ROUNDS.md`;
  - set `fanlib.DefaultFan = "arctic-p12-pro-pst-ln"`;
  - delete `fans/arctic-p12-pwm-pst.toml`;
  - update every library-fact test.

  Verify: `make check` and `make e2e` pass, and `sil up` without `--fan` shows `arctic-p12-pro-pst-ln` on all ports in `sil status`.

## 10. Review and close-out

- [x] 10.1 Generate the final report of the promoted fan on c1, c2 and the hold-out. The maintainer reviews it and accepts or asks for changes. Verify: the acceptance and its date are written in `ROUNDS.md`.
- [x] 10.2 Update the records:
  - `.planning/REQUIREMENTS.md`: CAL-01 complete; CAL-02 reworded to "accepted by the maintainer after bounded refinement; unseen-recording rms reported" and complete; both pointing to this change.
  - `.planning/ROADMAP.md` and `STATE.md`: Phase 8 complete, the GSD plans 08-03, 08-05, 08-06 and 08-07 superseded by this change, A1 closed.
  - Delete `08-03-WIP.patch`.
  - Update `CAL/README.md` for the new files and say that `tolerance.toml` no longer judges the fan.

  Verify: `grep -n "CAL-0[12]" .planning/REQUIREMENTS.md` shows both complete, and `git status` is clean.

## Workflow follow-up

- Archive the change after 10.2 (`openspec archive p12-pro-model`).
- Later change: remove the now-unused tolerance machinery (`repeat`, pre-registration, per-family verdict, `tolerance.toml`).
