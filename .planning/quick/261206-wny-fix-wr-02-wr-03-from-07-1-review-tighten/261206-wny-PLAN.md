---
phase: quick-261206-wny
plan: 01
type: execute
wave: 1
depends_on: []
files_modified:
  - internal/analyze/fit/bands.go
  - internal/analyze/fit/recovery_test.go
  - internal/analyze/fit/identify_test.go
  - e2e/meter_recovery_known_test.go
  - e2e/meter_recovery_test.go
  - analyze/README.md
  - .planning/phases/07.1-model-iteration-and-host-leg-follow-ups/07.1-REVIEW-DISPOSITION.md
  - .planning/todos/pending/2026-12-06-tighten-carried-known-misses.md
  - .planning/todos/completed/2026-12-06-tighten-carried-known-misses.md
autonomous: true
requirements: [ANLZ-07]

estimate:
  tokens: 45000
  raw_tokens: 45000
  tasks: 3
  confidence: low

must_haves:
  truths:
    - "A carried miss on the other side of the truth from its recorded value is unexpected: tach.noise_rpm fitted 13.3 (truth 20, recorded 26.7) fails, where the old rule accepted about 7.3 to 32.7 (WR-02 a)"
    - "A carried miss further out than its recorded value plus fit.KnownMissSlack (a tenth) of its band is unexpected: tach.noise_rpm is known only for a fitted value in (26, 27.3] (WR-02 a)"
    - "A row whose Truth or Fitted is NaN or infinite while the other is finite is never known and never cleared; it is unexpected (WR-02 b, c)"
    - "fit.ClassifyRecovery itself rejects an entry with an empty WhyPrefix: it reports the entry as unexpected and carries nothing with it (WR-02 b)"
    - "The Noctua seed-21 tau_up carry is classified by fit.ClassifyRecovery over rows built from fit.RecoveryRows; the row's kind comes from the fit (value out of band vs path not written measured), so a tau_up whose provenance is not measured fails even when its value is in band (WR-03)"
    - "No recovery band, tolerance or seed changes (P-09) and GOFLAGS=-p=1 make check is green"
  artifacts:
    - path: "internal/analyze/fit/bands.go"
      provides: "ClassifyRecovery with a direction-aware, NaN-safe window and in-function rejection of an empty WhyPrefix; exported KnownMissSlack; tau rows of RecoveryRows whose Why starts with a stable kind"
      contains: "KnownMissSlack"
    - path: "internal/analyze/fit/recovery_test.go"
      provides: "TestClassifyRecovery cases for wrong side, beyond recorded plus slack, NaN, empty WhyPrefix; holdRows/holdClassify routing the hold taus through ClassifyRecovery; TestHoldKnownCarriesOnlyItsMiss with a kind-mismatch case"
      contains: "holdClassify"
    - path: "e2e/meter_recovery_known_test.go"
      provides: "guard of the committed host-leg list against the tightened window (wrong side, slack edge)"
      contains: "KnownMissSlack"
    - path: ".planning/todos/completed/2026-12-06-tighten-carried-known-misses.md"
      provides: "the task source, moved to completed"
  key_links:
    - from: "internal/analyze/fit/recovery_test.go checkHoldTaus"
      to: "fit.ClassifyRecovery"
      via: "holdClassify(seed, truth, res) = ClassifyRecovery(holdRows(truth, res), holdKnown[seed])"
      pattern: "ClassifyRecovery\\(holdRows"
    - from: "holdKnown WhyPrefix"
      to: "RecoveryRows tau row Why"
      via: "stable kind text `more than 15 % from the truth` at the start of the tau Why"
      pattern: "more than 15 % from the truth"
    - from: "e2e/meter_recovery_test.go TestMeterRecovery"
      to: "fit.ClassifyRecovery"
      via: "knownRecoveryMisses (tach.noise_rpm, 26.7) judged by the tightened window"
      pattern: "fit.ClassifyRecovery\\("
---

<objective>
Fix WR-02 and WR-03 of the 07.1 code review (maintainer decision 2026-12-06: "Later, as a /gsd-quick", todo `2026-12-06-tighten-carried-known-misses`): tighten the two carried known-miss checks so a carry covers exactly the named miss.

- WR-02: `fit.ClassifyRecovery` "no worse than recorded" ignores direction, allows a whole extra band, NaN defeats it, and an empty WhyPrefix is not rejected inside the function. Make it direction-aware (same side of the truth, not further out than the recorded value plus a small slack), NaN-safe, and reject an empty WhyPrefix in the function.
- WR-03: `holdKnown` (Noctua seed 21, `tau_up` 1.178) has a tautological kind check, because `holdVerdict` writes the why text itself. Move the hold-fan taus onto `ClassifyRecovery` with rows built from `fit.RecoveryRows`, whose kind comes from the fit, so there is one mechanism and the kind check can actually fail.

Purpose: the carried misses of ANLZ-07 (host-leg `tach.noise_rpm`, Noctua seed-21 `tau_up`) must not hide a different regression on the same path. P-09 holds: no band, tolerance or seed changes.
Output: tightened classifier plus tests that would have caught each defect, the hold check on the shared classifier, updated docs, the review dispositions marked fixed, and the todo moved to `.planning/todos/completed/`.
</objective>

<execution_context>
@~/.claude/gsd-core/workflows/execute-plan.md
@~/.claude/gsd-core/templates/summary.md
</execution_context>

<context>
@.planning/STATE.md
@.claude/CLAUDE.md
@.planning/todos/pending/2026-12-06-tighten-carried-known-misses.md
@.planning/phases/07.1-model-iteration-and-host-leg-follow-ups/07.1-REVIEW.md
@.planning/phases/07.1-model-iteration-and-host-leg-follow-ups/07.1-REVIEW-DISPOSITION.md

Source files (read each once):
@internal/analyze/fit/bands.go
@internal/analyze/fit/recovery_test.go
@e2e/meter_recovery_known_test.go

Facts observed at planning time (HEAD 5d3f9ab, 2026-12-06):
- `ClassifyRecovery` is in `internal/analyze/fit/bands.go` (about lines 212-259). It currently accepts a known miss when the absolute current error is at most the absolute recorded error plus `r.Band`. The comparison is written so that NaN passes.
- `RecoveryRows` tau rows (bands.go, about line 90) write Why as the percentage first, then `from the truth (band 15 %)`. That prefix depends on the value, so no WhyPrefix can name it. No code or test asserts this text (grep for `from the truth` finds only the noise and duty texts in tests).
- `ProvenanceRows` rows and the flat-and-measured rows of `RecoveryRows` have Truth and Fitted both NaN (value-less rows).
- `holdKnown`, `holdVerdict`, `checkHoldTaus` and `TestHoldKnownCarriesOnlyItsMiss` are in `internal/analyze/fit/recovery_test.go` (about lines 374-460). `checkHoldTaus` is called from `TestRecoveryHoldFan` (recovery_test.go, about line 360, passes `p` = `f.res.Params`) and from `TestFitHoldFan` (`internal/analyze/fit/identify_test.go` line 178, passes `p` = `res.Params`). Both judge the same fit: `cachedFit(noctuaFile, measure.DefaultPlan(), 21)` has the same cache key, `fitSeed` = 21, and both log the identical line `tau_up 1.178 is 17.8 % from 1`.
- Probe over seeds 21 to 26 (Noctua, default plan): tau_up 1.178/1/0.973/0.91/0.978/0.936, tau_down 2.572/2.5/2.366/2.542/2.591/2.555. Every tau is written `measured`, so adding the provenance kind to the hold rows turns no seed red.
- `TestClassifyRecovery` (recovery_test.go, about line 631) uses entries with an empty WhyPrefix and expects coast_tau 1.7 (truth 6, recorded 2.53, band 0.9) to be known. Both depend on the defects and must change.
- `e2e/meter_recovery_known_test.go` has build tag `sil_e2e`. Its TestMain needs docker and the pinned image (both present). `go test -tags sil_e2e -count=1 -run '^TestMeterRecoveryKnownMisses$' ./e2e/` runs in under 1 s. Its "worse" case uses 32.7 + 0.5, and its comment calls 32.7 the edge.
- `make check` = fmt-check, vet (includes `go vet -tags sil_e2e ./e2e/`), test (`go test -race ./...`), test-cpp. STATE.md records `internal/cli` `TestFanAnalyzeRunAbort/interrupted` as load-sensitive (it can flake). If only that test fails, rerun once and note it in the SUMMARY. Do not fix it here.
- `.planning/todos/completed/` does not exist yet. The GSD convention (check-todos workflow) is to move the file from `pending/` to `completed/`.
</context>

<tasks>

<task type="tracer" tdd="true">
  <name>Task 1: WR-02 end to end: tighten fit.ClassifyRecovery and prove it on the carried tach.noise_rpm (fit unit tests, twin, e2e guard)</name>
  <files>internal/analyze/fit/bands.go, internal/analyze/fit/recovery_test.go, e2e/meter_recovery_known_test.go, e2e/meter_recovery_test.go</files>
  <behavior>
    Write these as failing tests first (RED). Each one passes, or is classified wrongly, on HEAD today:
    - Wrong side: entry {tach.noise_rpm, Fitted 26.7, WhyPrefix `more than 30 % from the truth`}. A missed row with truth 20, band 6, fitted 13.3 and that Why gives known 0, unexpected 1, and the line contains `changed side`. Today it is known.
    - Beyond recorded plus slack: same entry. Fitted 27.4 is unexpected, and the line contains `got worse`. Fitted 27.2 is known. Fitted 26.7 (the recorded run) is known.
    - "Better but still out" on the recorded side stays known: the coast_tau entry (truth 6, recorded 2.53, band 0.9) with fitted 3.0 is known.
    - Coast_tau 1.7, which the old rule accepted under "recorded error plus one band", is now unexpected (got worse). 2.48 is known (inside the slack). 9.47 (the mirror) is unexpected and the line contains `changed side`.
    - NaN fitted on a missed row of a known path (truth 20, band 6, Fitted NaN, matching Why) is unexpected, and the line contains `not finite`.
    - NaN fitted on a row that is NOT missed (RecoveryRows reads NaN as in band) of a known path is unexpected, not cleared, and contains `not finite`. The same row on an unlisted path is also unexpected.
    - Value-less rows (Truth and Fitted both NaN, a ProvenanceRows row): an entry with Fitted NaN and the matching WhyPrefix makes the missed row known. The same entry with a finite Fitted (for example 0.05) makes it unexpected, and the line contains `disagree on having a value`. An entry with Fitted NaN on a valued row (truth 20, fitted 26.7) is unexpected with the same note.
    - Empty WhyPrefix: list [{tach.noise_rpm, 26.7, ""}] with the missed noise row at 26.7 gives known 0, cleared 0 and unexpected 2: one line `tach.noise_rpm: carried without its kind (empty WhyPrefix)`, plus the row as an unlisted miss. With no row on that path, unexpected is 1 (the entry line). With a not-missed noise row (24.5), cleared is 0 and unexpected is 1.
    - The existing subtests keep their meaning: "recorded run" (two known), "another parameter misses", "a known miss clears", "a known miss changes kind" (stop.duty, recorded 0.05 at the truth 0.05: recorded error 0 means the window is the truth plus or minus the slack, so it stays known), and "an empty list classifies every miss unexpected". Give the two entries of the shared `known` fixture the WhyPrefix `outside` (the Why that the `row` helper writes), so they are not rejected as kind-less.
  </behavior>
  <action>
    In `internal/analyze/fit/bands.go`, per WR-02 of 07.1-REVIEW.md and the todo:
    1. Add an exported constant `KnownMissSlack = 0.1` next to `KnownMiss`, not inside the band const block, whose comment says its bands are never tuned. Doc comment: it is the fraction of a row's band that a carried miss may lie beyond its recorded value, so it covers run-to-run jitter of the host leg. It is not a recovery band, and P-09 bands stay as they are.
    2. Rewrite the `KnownMiss` doc. WhyPrefix must not be empty: `ClassifyRecovery` rejects an entry without it. Fitted is the value the recorded run wrote, or NaN for a value-less row (ProvenanceRows, flat-and-measured rows).
    3. Rewrite `ClassifyRecovery`, keeping its signature and return order. Steps:
       a. Before the row loop, report every entry with an empty WhyPrefix as one unexpected line `<path>: carried without its kind (empty WhyPrefix)`. Keep it out of the path map, so it carries nothing.
       b. For each row, first decide whether it can be judged. It is valued when Truth and Fitted are both finite (not NaN, not infinite). It is value-less when both are NaN. Otherwise it gets one unexpected line (the usual row line plus ` (value not finite, not judged)`), whether or not it is missed or listed, and nothing more is done with it. This closes review item (c): a NaN fitted value read as in band is no longer cleared.
       c. A row that is not missed on a listed path is cleared (unchanged). A missed unlisted row is unexpected (unchanged). A missed listed row whose Why lacks the WhyPrefix is unexpected with ` (known miss changed kind)` (unchanged text).
       d. For a missed listed row of the right kind: when the row is value-less, it is known only if the entry's Fitted is NaN. When the row is valued, the entry's Fitted must be finite. Any mismatch is unexpected with ` (known miss entry and row disagree on having a value)`.
       e. Valued rows: let the recorded signed error be the entry's Fitted minus Truth, the current signed error be the row's Fitted minus Truth, and the slack be KnownMissSlack times the row's Band. The allowed window of the signed error is from min(0, recorded) minus slack to max(0, recorded) plus slack. Write it as a positive inside test (low at most current, and current at most high), so any NaN falls to unexpected. Inside means known. Outside means unexpected: when the recorded error is non-zero and the current error has the opposite sign, use ` (known miss changed side of the truth: recorded fitted %g, allowed fitted %g to %g)`, otherwise ` (known miss got worse: recorded fitted %g, allowed fitted %g to %g)`. The allowed bounds are in fitted units (Truth plus the window ends).
       f. Update the `ClassifyRecovery` doc comment to describe exactly this: kind first, then the same side of the truth and no further out than recorded plus KnownMissSlack of the band. Also say that NaN or infinite values are unexpected and that an empty WhyPrefix is rejected. Keep the note that the twin, the hold-fan check (Task 2) and the e2e host leg share it.
    In `internal/analyze/fit/recovery_test.go`, update `TestClassifyRecovery` as in `<behavior>`. Add subtests "a known miss on the other side of the truth", "a known miss beyond its recorded value plus the slack", "a NaN value is never known or cleared", "a value-less row is carried only by a value-less entry" and "an empty WhyPrefix is rejected". Fix the "a known miss gets worse" subtest: 1.5 and 1.7 unexpected, 2.48 and 3.0 known. Compute edges from `KnownMissSlack`, and do not hard-code a whole band. Update the test's doc comment.
    In `e2e/meter_recovery_known_test.go`, inside the existing subtest, replace the "worse" case. Compute the edge as 26.7 plus `fit.KnownMissSlack` times 6 (about 27.3), and check edge plus 0.1 is unexpected with `got worse` and edge minus 0.1 is known. Add "the mirror on the other side of the truth" (20 minus 6.7 = 13.3), unexpected with `changed side`. That value was known under the old rule. Fix the stale "32.7 is the edge" comment. Keep the list guard, the empty-WhyPrefix guard and the stop.duty block unchanged.
    In `e2e/meter_recovery_test.go`, change only the `knownRecoveryMisses` doc comment (about lines 183-188). It now says that a different kind, a value on the other side of the truth, or a value further out than the recorded 26.7 plus `fit.KnownMissSlack` of the band (known window above the band edge 26 up to about 27.3) fails the host leg. Do not change the list entry, the seed or any band. The opt-in host leg (`make e2e-meter-recovery`, about 25 min of real time) is NOT run by this task. Say so in the SUMMARY.
    Commit with a message containing `261206-wny`, for example `fix(quick-261206-wny): direction-aware, NaN-safe carried-miss window in fit.ClassifyRecovery (WR-02)`.
  </action>
  <verify>
    <automated>go test -count=1 -run 'TestClassifyRecovery|TestRecoveryBandsHostConditions|TestProvenanceRows|TestCheckRecoveryNamesTheMiss' ./internal/analyze/fit/ && go test -tags sil_e2e -count=1 -run '^TestMeterRecoveryKnownMisses$' ./e2e/ && go vet ./internal/analyze/fit/ && go vet -tags sil_e2e ./e2e/ && grep -q 'KnownMissSlack' e2e/meter_recovery_test.go</automated>
  </verify>
  <done>The new TestClassifyRecovery subtests failed on the old classifier and pass on the new one (record the RED run in the SUMMARY). The twin (`TestRecoveryBandsHostConditions`) stays green with an empty `twinKnown`. The e2e guard passes with the wrong-side and slack-edge cases. The tach.noise_rpm carry is known only in (26, 27.3].</done>
</task>

<task type="auto" tdd="true">
  <name>Task 2: WR-03: route the hold-fan taus through fit.ClassifyRecovery with a fit-derived kind</name>
  <files>internal/analyze/fit/bands.go, internal/analyze/fit/recovery_test.go, internal/analyze/fit/identify_test.go</files>
  <behavior>
    `TestHoldKnownCarriesOnlyItsMiss` (rewritten) drives `holdClassify` with synthetic inputs: truth Params with TauUp 1 and TauDown 2.5, and a Result whose Params set TauUp and TauDown and whose Provenance gives each tau path a kind. It checks known, unexpected and cleared:
    - the carried miss: seed 21, tau_up 1.178 measured, tau_down 2.5 measured. Expect known 1 (the tau_up line), unexpected 0.
    - the same miss on seed 22: unexpected 1.
    - another path on seed 21 (tau_down 2.9 measured, tau_up 1.0): unexpected 1.
    - worse on seed 21 (tau_up 1.25): unexpected, contains `got worse`.
    - the mirror on seed 21 (tau_up 0.822): unexpected, contains `changed side`.
    - better but still out of band on seed 21 (tau_up 1.16): known. This is deliberate. The hold check now follows the shared "no worse than recorded" contract instead of the old exact-value match. Say so in the test comment and the SUMMARY.
    - back within band on seed 21 (tau_up 1.1 measured): cleared 1.
    - kind mismatch on seed 21: tau_up 1.178 with provenance `unobservable`. Expect unexpected, containing `changed kind`. This is the case the old tautological check could never produce.
    - kind mismatch, value in band, on seed 21: tau_up 1.0 with provenance `unobservable`. Expect unexpected, not cleared. Today this reads as "cleared" and passes.
    - an ordinary seed within band (seed 22, tau_up 1.0 measured): nothing reported.
  </behavior>
  <action>
    Per WR-03 of 07.1-REVIEW.md ("route the hold-fan taus through ClassifyRecovery with rows, so there is one mechanism"):
    1. In `internal/analyze/fit/bands.go`, change only the tau row Why of `RecoveryRows` so it starts with a stable kind, like the noise row does. The new text is `more than 15 % from the truth: 17.8 %`, built from `TauBand*100` with `%.0f` and the measured relative error with `%.1f`. Keep the condition, the band and the row order unchanged. No code or test reads the old text (checked at planning time). The new form makes the tau miss nameable by a WhyPrefix.
    2. In `internal/analyze/fit/recovery_test.go`, delete `holdVerdict` and add two test helpers:
       - `holdRows(truth model.Params, res Result) []Row`: the `dynamics.tau_up_s` and `dynamics.tau_down_s` rows of `RecoveryRows(truth, res.Params, res)`. When a tau path's provenance (`provKindOf(res.Params, path)`) is not `model.KindMeasured`, the row is missed and its Why becomes `provenance "<kind>", want measured: <reason from unobservableReasonOf>`, the same shape `RecoveryRows` uses for stop.duty. A tau row therefore has two kinds that come from the fit: a measured value out of band, and a path not written measured.
       - `holdClassify(seed uint64, truth model.Params, res Result) (known, unexpected, cleared []string)`, which returns `ClassifyRecovery(holdRows(truth, res), holdKnown[seed])`.
    3. Change `checkHoldTaus` to take `res Result` instead of `p model.Params` (the signature becomes t, seed, who, res, truth). It calls `holdClassify`, reports each unexpected line with `t.Errorf`, logs each known line with the existing `known miss (D-06 deviation, 07.1-04 plan-keep-carry)` prefix, and logs each cleared path with `known miss CLEARED ... remove its holdKnown entry`. Update both callers: `TestRecoveryHoldFan` passes `f.res`, and `TestFitHoldFan` in `internal/analyze/fit/identify_test.go` line 178 passes `res`.
    4. Change the `holdKnown` entry for seed 21 to WhyPrefix `more than 15 % from the truth`, with Fitted 1.178 and the path unchanged. Rewrite its doc comment:
       - The kind is the fit's own (`RecoveryRows` tau text for a measured value out of band; a path not written measured is the other kind and fails).
       - Classification is by `ClassifyRecovery` (same side of the truth, up to the recorded value plus `KnownMissSlack` of the 15 % band).
       - The carry covers one recording, `cachedFit(noctuaFile, measure.DefaultPlan(), 21)`, which both `TestRecoveryHoldFan` seed 21 and `TestFitHoldFan` (`fitSeed` 21) judge under the same cache key. A new caller at seed 21 with another fan or plan must not rely on it.
       - Band (15 %), seeds and every other value are as they were (P-09).
       Keep the decision reference (07.1-04 plan-keep-carry).
    5. Rewrite `TestHoldKnownCarriesOnlyItsMiss` as in `<behavior>`. Keep the table style.
    Do not change `TauBand`, the seed list, `fitSeed`, or the 15 % judgement itself.
    Commit with a message containing `261206-wny`, for example `fix(quick-261206-wny): hold-fan taus through fit.ClassifyRecovery with a fit-derived kind (WR-03)`.
  </action>
  <verify>
    <automated>go test -count=1 -run 'TestHoldKnownCarriesOnlyItsMiss|TestRecoveryHoldFan|TestFitHoldFan|TestCheckRecoveryNamesTheMiss|TestClassifyRecovery|TestRecoveryBandsHostConditions' ./internal/analyze/fit/ && out=$(go test -count=1 -v -run 'TestRecoveryHoldFan|TestFitHoldFan' ./internal/analyze/fit/) && printf '%s\n' "$out" | grep -q 'recovery_test.go:[0-9]*: noctua seed 21: known miss.*dynamics.tau_up_s: truth 1, fitted 1.178' && printf '%s\n' "$out" | grep -q 'identify_test.go:[0-9]*: noctua default plan: known miss.*dynamics.tau_up_s: truth 1, fitted 1.178' && SIL_ANALYZE_SEEDS=12 go test -count=1 -run 'TestRecoveryHoldFan' ./internal/analyze/fit/ && ! grep -n 'func holdVerdict' internal/analyze/fit/recovery_test.go</automated>
  </verify>
  <done>The hold-fan taus are judged only by ClassifyRecovery. Seed 21 logs exactly two known tau_up lines (TestRecoveryHoldFan and TestFitHoldFan). Seeds 21 to 26 stay green. The kind-mismatch cases fail as unexpected, including the in-band unobservable tau_up. holdVerdict is gone.</done>
</task>

<task type="auto">
  <name>Task 3: Docs, dispositions, todo to completed, full gate</name>
  <files>analyze/README.md, .planning/phases/07.1-model-iteration-and-host-leg-follow-ups/07.1-REVIEW-DISPOSITION.md, .planning/todos/pending/2026-12-06-tighten-carried-known-misses.md, .planning/todos/completed/2026-12-06-tighten-carried-known-misses.md</files>
  <action>
    1. In `analyze/README.md`, edit the "Known state (2026-12-06, Phase 07.1)" paragraph (about lines 261-264), in the sentence that starts "A carried miss is matched by path and kind". Replace its old allowance clause (recorded error plus one band) with the new rule. The test fails on any other miss, on another kind of miss on the same path, on a known one on the other side of the truth or further out than its recorded value plus `fit.KnownMissSlack` (a tenth) of its band, and on a non-finite value, and `fit.ClassifyRecovery` rejects an entry without its kind. Add one clause that the Noctua seed-21 tau_up carry of the fit tests uses the same classifier (quick 261206-wny). Keep the rest of the paragraph unchanged.
    2. In `.planning/phases/07.1-model-iteration-and-host-leg-follow-ups/07.1-REVIEW-DISPOSITION.md`, set the Disposition of rows WR-02 and WR-03 to `fixed: quick 261206-wny` and add the commit short hashes of Tasks 1 and 2 to the Note. Leave every other row as it is.
    3. Move the todo per the GSD convention: create `.planning/todos/completed/` and `git mv .planning/todos/pending/2026-12-06-tighten-carried-known-misses.md .planning/todos/completed/`. Leave the other pending todo (meter firmware idle) in place.
    4. Run the full gate `GOFLAGS=-p=1 make check` (it can take several minutes; use a timeout of 20 min or more). If only `internal/cli` `TestFanAnalyzeRunAbort/interrupted` fails (a load-sensitive timing test recorded in STATE.md), rerun once and record both runs in the SUMMARY. Any other failure is a real one: fix it within the scope of this plan, or stop and report.
    5. Check P-09 against the planning-time base 5d3f9ab. The diff of `internal/analyze/fit/bands.go` changes none of the band constant declarations or `bandEps`. The diffs of `internal/analyze/fit/recovery_test.go`, `internal/analyze/fit/fit_test.go` and `e2e/meter_recovery_test.go` change neither the seed list nor `fitSeed`/`meterRecoverySeed`.
    Commit the README, disposition and todo move with a message containing `261206-wny`, for example `docs(quick-261206-wny): carried-miss rule in README, WR-02/WR-03 fixed, todo completed`. Do not commit PLAN.md, SUMMARY.md or STATE.md; the orchestrator commits those.
  </action>
  <verify>
    <automated>GOFLAGS=-p=1 make check && test -f .planning/todos/completed/2026-12-06-tighten-carried-known-misses.md && test ! -e .planning/todos/pending/2026-12-06-tighten-carried-known-misses.md && grep -q 'KnownMissSlack' analyze/README.md && grep -qE '^\| WR-02 \|.*fixed: quick 261206-wny' .planning/phases/07.1-model-iteration-and-host-leg-follow-ups/07.1-REVIEW-DISPOSITION.md && grep -qE '^\| WR-03 \|.*fixed: quick 261206-wny' .planning/phases/07.1-model-iteration-and-host-leg-follow-ups/07.1-REVIEW-DISPOSITION.md && db=$(git diff 5d3f9ab -- internal/analyze/fit/bands.go) && test -z "$(printf '%s\n' "$db" | grep -E '^[-+][[:space:]]*(TauBand|DelayBand|NoiseBand|RampStep|StrictBandRPM|StrictBandFrac|RelaxedBandRPM|RelaxedBandFrac|bandEps)[[:space:]]*=')" && ds=$(git diff 5d3f9ab -- internal/analyze/fit/recovery_test.go internal/analyze/fit/fit_test.go e2e/meter_recovery_test.go) && test -z "$(printf '%s\n' "$ds" | grep -E '^[-+].*(21 \+ uint64\(i\)|const fitSeed|const meterRecoverySeed)')"</automated>
  </verify>
  <done>`GOFLAGS=-p=1 make check` is green. The README states the tightened rule. WR-02 and WR-03 read `fixed: quick 261206-wny` with commit hashes. The todo is in `.planning/todos/completed/` and no longer in `pending/`. No band constant, bandEps or seed changed against 5d3f9ab.</done>
</task>

</tasks>

<threat_model>
## Trust Boundaries

| Boundary | Description |
|----------|-------------|
| none crossed | In-process classifier and test code. No network, no user input, no new dependency, no package install. The asset is the integrity of the ANLZ-07 regression gate: a carried-miss allowlist must not mask a different regression |

## STRIDE Threat Register

| Threat ID | Category | Component | Severity | Disposition | Mitigation Plan |
|-----------|----------|-----------|----------|-------------|-----------------|
| T-wny-01 | Tampering (gate integrity) | `fit.ClassifyRecovery` known-miss window | medium | mitigate | Direction-aware window (recorded value plus KnownMissSlack of the band) written as a positive inside test so NaN falls out. Partially non-finite rows are unexpected. Empty WhyPrefix rejected in the function. Task 1 unit tests cover wrong side, beyond slack, NaN and empty prefix |
| T-wny-02 | Tampering (gate integrity) | hold-fan carry `holdKnown` | low | mitigate | Hold taus classified by the shared `ClassifyRecovery` over rows whose kind comes from the fit (value out of band vs path not measured). Task 2 tests include a kind mismatch at the carried value and an in-band unobservable tau that used to pass as cleared |
| T-wny-03 | Repudiation | allowlist provenance | low | accept | Entries stay maintainer-decided and documented with their decision IDs. The e2e list guard (exactly tach.noise_rpm, non-empty WhyPrefix) is kept. No new entry is added by this plan |
</threat_model>

<verification>
- Task 1: new TestClassifyRecovery subtests RED on the old classifier and GREEN on the new one. Twin green. e2e guard green with the wrong-side and slack-edge cases.
- Task 2: two known tau_up lines at seed 21 (one per caller). Seeds 21 to 26 green. Kind-mismatch cases unexpected. `holdVerdict` removed.
- Task 3: `GOFLAGS=-p=1 make check` green. P-09 diff gates empty. Docs and dispositions updated. Todo moved.
</verification>

<success_criteria>
- WR-02: `fit.ClassifyRecovery` accepts a carried miss only of its kind, on its recorded side of the truth, and no further out than the recorded value plus a tenth of the band. NaN or infinite values are unexpected. An empty WhyPrefix is rejected in the function. Tests exist that fail without each fix.
- WR-03: the Noctua seed-21 tau_up carry uses the same classifier with a kind that can fail. A test fails when the kind does not match.
- Bands, tolerances and seeds unchanged (P-09). `GOFLAGS=-p=1 make check` green. Todo in `.planning/todos/completed/`. Every commit message contains `261206-wny`.
</success_criteria>

<output>
Create `.planning/quick/261206-wny-fix-wr-02-wr-03-from-07-1-review-tighten/261206-wny-SUMMARY.md` with `status: complete` in its frontmatter when done. Record:
- the RED runs of Tasks 1 and 2;
- the deliberate change that a better-but-still-out hold value (1.16) is now known;
- that the opt-in host leg (`make e2e-meter-recovery`) was not run, and that its tach.noise_rpm carry now holds only in (26, 27.3];
- any rerun of the load-sensitive `internal/cli` test.
</output>
