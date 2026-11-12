---
phase: 05-fault-injection
fixed_at: 2026-11-12T00:00:00Z
review_path: .planning/phases/05-fault-injection/05-REVIEW.md
iteration: 1
findings_in_scope: 2
fixed: 2
skipped: 0
status: all_fixed
---

# Phase 5: Code Review Fix Report

**Fixed at:** 2026-11-12
**Source review:** .planning/phases/05-fault-injection/05-REVIEW.md
**Iteration:** 1

**Summary:**
- Findings in scope: 2 (Critical and Warning; Info findings IN-01..IN-05 are out of scope)
- Fixed: 2
- Skipped: 0

Verification ran in the isolated review-fix worktree (`.claude/worktrees/rf-05-*`, branch
`gsd-reviewfix/05-*`), not the main checkout. The worktree has the same source and Go module cache, so the
numbers are reproducible from the main checkout once the branch is fast-forwarded.

## Fixed Issues

### WR-01: Fault flags that have left the 60 s window are drawn pinned to the left edge

**Files modified:** `ui/web/js/plot.js`, `uitest/marks_test.go`
**Commit:** 49ba4c1
**Applied fix:** `drawFlags` skips a flag whose `t` is before the scale minimum (no triangle, no label, no box)
and draws the others at their own x instead of clamping with `Math.max(f.t, xmin)`. The boxes are now built
with `push` and reversed, so `faultMarkBoxes(port).flags` stays dense and in seq order (the review's sketch
of null holes would have changed the array length the tests read). `MARK_KEEP_S` stays at 62 s, the join
still delivers those 2 s of marks and intervals keep their clipped start. New uitest
`TestFaultMarksFlagOutsideWindow` publishes a set at 28 s and an update at 40 s with the newest sample at
89.9 s (window start 29.9 s, marks kept from 27.9 s) and asserts that both flags stay in `marksFor(1)` while
`faultMarkBoxes(1).flags` holds only the update flag, away from the left edge. The test failed before the
change and passes after it.
**Verification:** `node --check` on the module, `go test ./ui/` ok, `go vet -tags sil_ui ./uitest/` clean,
`make test-ui UI_RUN='TestFaultMarks|TestPlot'` all PASS (11 FaultMarks tests incl. the new one, TestPlotGap,
TestPlotRestartGap), full `make test-ui` PASS (see the flake note below).

### WR-02: Clear endpoint treats `null`, `{}` and trailing garbage as "clear every port"

**Files modified:** `internal/control/operations.go`, `internal/control/control_test.go`
**Commit:** 9d67407
**Applied fix:** New helper `endOfBody(dec)` (a `dec.Token()` that must return `io.EOF`; the review's
`dec.More()` would let a stray `}` through) is applied after the one Decode in `opFaultClear` and `opFaultSet`.
`opFaultClear` decodes into a `*FaultClearRequest`, so a bare `null` is refused as `invalid_argument` and
anything after the JSON value is refused as `invalid_argument`. The empty/blank body still clears every
port.

Deviation from the review: `{}` is NOT refused. `Client.ClearFault` marshals a `FaultClearRequest` with
`omitempty` port and kind, so `sil fault clear` (clear-all) sends exactly `{}`; refusing it would break the
CLI. `{"port":null}` is also still accepted (existing test case). The page always sends port and kind. The
`opSet`, `opPress` and older optional-body handlers were left alone (the review rates their blast radius as one
validated request); `endOfBody` is ready to reuse there.

Tests added to `TestFaultHandlers`: clear refuses `null`, `null x`, `{"port":1} x`, `{"port":1}}`,
`{"port":1}{"port":2}` and accepts trailing whitespace; set refuses trailing garbage and two objects. All
refused forms reach no `Control` call. Seven of these cases failed before the change.
**Status:** fixed (logic change in request validation; the `{}` decision deserves a maintainer look).
**Verification:** `gofmt -l` clean, `go vet ./internal/control/` clean, `go test -race -count=1 ./internal/...`
all packages ok.

## Test run notes

- `go test -race -count=1 ./internal/...`: ok for all 16 packages with tests.
- `make test-ui UI_RUN='.'`: PASS (100.7 s) on the final code. Two earlier full runs failed in
  `TestFaultBankCatalogStates` ("no banks before the catalog answered", faults_test.go:605, a timing check
  taken right after the CONNECTING text). That test runs before marks_test.go, passes alone and in the
  `TestFaultBank|TestFaultKey` subset three times with and without the change, and passed in the third full
  run, so it is a pre-existing timing flake, not caused by these fixes. It is not in scope here.

---

_Fixed: 2026-11-12_
_Fixer: Claude (gsd-code-fixer)_
_Iteration: 1_
