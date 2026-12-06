package fit

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const realDefault = "../../../testdata/real/arctic-p12-default-r1.ndjson"

// TestScanFlat pins the rule of scanFlat without a fit (G-WR-02, G-IN-01), for both duty thresholds: a gap just
// under FlatDelta noise variances is flat with the whole-recording wording, a gap equal to it is not, a gap of
// -FlatDelta or less asks to move to the neighbour, a gap just above that is flat again, and a scan without a
// neighbour leaves the entry alone. The numbers are exact in binary floating point.
func TestScanFlat(t *testing.T) {
	const sigma2 = 2.0
	lim := FlatDelta * sigma2
	const best, second = 0.06, 0.05
	scanOf := func(gap float64) scan {
		return scan{BestDuty: best, BestV: 1000, SecondDuty: second, SecondV: 1000 + gap}
	}
	for _, c := range []struct {
		path, dyn string
	}{{"stop.duty", "tau_down and coast_tau"}, {"start.duty", "tau_up and the start delay"}} {
		name := strings.TrimSuffix(c.path, ".duty") + " duty"
		t.Run(c.path, func(t *testing.T) {
			for _, k := range []struct {
				why       string
				gap       float64
				whole     bool
				idFlat    bool
				wantFlat  bool
				wantMove  bool
				wantWords []string
			}{
				{"just under the bar", lim - 1e-6, true, false, true, false, []string{"cannot separate " + name, "whole recording", c.dyn, "|gap| < 20"}},
				{"exactly the bar", lim, true, false, false, false, nil},
				{"well above the bar", 10 * lim, true, false, false, false, nil},
				{"a tie", 0, true, false, true, false, []string{"cannot separate"}},
				{"a little in favour of the neighbour", -lim + 1e-6, true, false, true, false, []string{"cannot separate"}},
				{"exactly the negative bar", -lim, true, false, true, true, []string{"whole recording prefers " + name + " 0.05 to 0.06", "20 noise variances", c.dyn, "moved to 0.05"}},
				{"clearly in favour of the neighbour", -30 * lim, true, false, true, true, []string{"whole recording prefers"}},
				{"clearly in favour, the one-at-a-time probe already flat", -30 * lim, true, true, true, true, []string{"whole recording prefers"}},
				{"a flat probe stays flat above the bar", 3 * lim, true, true, true, false, nil},
				{"a grid scan keeps the ramp wording", lim - 1e-6, false, false, true, false, []string{"the ramp cannot separate duty 0.06 from 0.05"}},
				{"a grid scan never moves", -30 * lim, false, false, true, false, []string{"the ramp cannot separate"}},
			} {
				id := Ident{Path: c.path, Flat: k.idFlat, Reason: "probe"}
				got := scanFlat(id, scanOf(k.gap), sigma2, k.whole)
				if got.Flat != k.wantFlat || got.move != k.wantMove {
					t.Errorf("%s: Flat %v move %v, want %v %v (reason %q)", k.why, got.Flat, got.move, k.wantFlat, k.wantMove, got.Reason)
				}
				if k.wantMove && got.moveTo != second {
					t.Errorf("%s: moveTo %g, want the neighbour %g", k.why, got.moveTo, second)
				}
				for _, w := range k.wantWords {
					if !strings.Contains(got.Reason, w) {
						t.Errorf("%s: reason %q lacks %q", k.why, got.Reason, w)
					}
				}
				if !k.wantFlat && !reflect.DeepEqual(got, id) {
					t.Errorf("%s: a clear gap changed the entry: %+v", k.why, got)
				}
				if k.idFlat && !k.wantMove && got.Reason != "probe" && k.gap >= lim {
					t.Errorf("%s: the probe's reason was replaced: %q", k.why, got.Reason)
				}
			}
			// no neighbour: the scan's second value is +Inf and the entry is left alone.
			id := Ident{Path: c.path}
			if got := scanFlat(id, scan{BestDuty: best, BestV: 1000, SecondV: math.Inf(1)}, sigma2, true); !reflect.DeepEqual(got, id) {
				t.Errorf("SecondV +Inf changed the entry: %+v", got)
			}
		})
	}
}

// TestRampDutiesAreApplied: a candidate threshold at a ramp step is the duty the board applied there when that
// is below the plan duty, so a threshold at the step cannot land on the wrong side of the applied duty. On the
// first real recording the plan's 0.09 ramp_up step was applied as 184/2047 = 0.08989 and its 0.08 ramp_down
// step as 0.08012; the first candidate is the applied duty, the second the plan duty. A simulated board
// applies the plan duty exactly, so every Phase 6 recording keeps its plan duties.
func TestRampDutiesAreApplied(t *testing.T) {
	rec := readReal(t)
	up := rampDuties(rec.Spans(), recording.RoleRampUp)
	down := rampDuties(rec.Spans(), recording.RoleRampDown)
	has := func(list []float64, want float64) bool {
		return slices.ContainsFunc(list, func(d float64) bool { return math.Abs(d-want) < 1e-9 })
	}
	if want := 184.0 / 2047; !has(up, want) || has(up, 0.09) {
		t.Errorf("ramp_up candidates %v, want %.6f (applied 184/2047) and not the plan duty 0.09", up, want)
	}
	if !has(down, 0.08) || has(down, 0.08012) {
		t.Errorf("ramp_down candidates %v, want the plan duty 0.08 (applied above it) and not the applied duty", down)
	}
	if want := 143.0 / 2047; !has(down, want) || has(down, 0.07) {
		t.Errorf("ramp_down candidates %v, want %.6f (the 0.07 step applied below it)", down, want)
	}

	sim := simulate(t, loadFan(t, arcticFile), measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	for _, s := range sim.Spans() {
		if s.CmdDuty != s.Duty {
			t.Fatalf("segment %d: a simulated board applied %g for the plan duty %g", s.Seg, s.CmdDuty, s.Duty)
		}
	}
	for _, d := range rampDuties(sim.Spans(), recording.RoleRampUp) {
		if math.Abs(d*100-math.Round(d*100)) > 1e-9 {
			t.Errorf("simulated ramp_up candidate %g is not on the plan's 0.01 grid", d)
		}
	}
}

func readReal(t *testing.T) *recording.Recording {
	t.Helper()
	f, err := os.Open(realDefault)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rec, err := recording.Read(f, "real")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// stepAbove is the ramp candidate of role directly above d: the threshold put one ramp step off.
func stepAbove(t *testing.T, spans []recording.Span, role string, d float64) float64 {
	t.Helper()
	for _, c := range rampDuties(spans, role) {
		if c > d+eps {
			return c
		}
	}
	t.Fatalf("no %s candidate above %g", role, d)
	return 0
}

// trueWorking is the working set of the true file p, with the dynamics vector x it replays at.
func trueWorking(p model.Params) (working, []float64) {
	w := working{
		stop: p.MinDuty, start: p.StartDuty, delay: p.StartDelay.Seconds(),
		tauUp: p.TauUp, tauDown: p.TauDown, coast: p.CoastTau, up: p.Curve.Up, down: p.Curve.Down,
	}
	return w, []float64{math.Log(w.tauUp), math.Log(w.tauDown), math.Log(w.coast), math.Log(w.delay)}
}

// TestStopProfileMinima: the profile of a threshold scores the chosen duty and each neighbour at their own
// minima (G-WR-01). On a synthetic Arctic recording, the reported neighbour is not above what a fresh
// two-parameter profile from firstScale (the wider simplex the old code never ran) finds for it, the chosen
// duty is not above its own value at x nor above its fresh profile, and two evaluations are identical.
func TestStopProfileMinima(t *testing.T) {
	t.Parallel()
	truth := loadFan(t, arcticFile)
	rec := simulate(t, truth, measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	pr := newProblem(rec, 0, truth.Tach.PPR)
	spans := pr.spans
	w, x := trueWorking(truth)
	from, to := pr.full()

	for _, th := range []threshold{stopThreshold, startThreshold} {
		t.Run(th.path, func(t *testing.T) {
			sc, at := pr.thresholdProfile(th, w, spans, x, nil)
			if math.IsInf(sc.SecondV, 1) {
				t.Fatalf("no neighbour for %s", th.path)
			}
			fresh := func(d float64) float64 { // one cold start at the wider simplex, both candidates the same way
				full := pr.dynamics(th.with(w, d), from, to)
				_, f, _ := NelderMead(func(y []float64) float64 {
					v := slices.Clone(x)
					v[th.idx[0]], v[th.idx[1]] = y[0], y[1]
					return full(v)
				}, []float64{x[th.idx[0]], x[th.idx[1]]}, firstScale, profileEvals, profileTol)
				return f
			}
			chosen := w.stop
			if th.path == "start.duty" {
				chosen = w.start
			}
			if sc.BestDuty != chosen {
				t.Errorf("BestDuty %g, want the chosen %g", sc.BestDuty, chosen)
			}
			if own := pr.dynamics(w, from, to)(x); sc.BestV > own {
				t.Errorf("chosen %g scores %g, above its value %g at the fit's own dynamics", chosen, sc.BestV, own)
			}
			if f := fresh(chosen); sc.BestV > f {
				t.Errorf("chosen %g scores %g, above a fresh profile's %g", chosen, sc.BestV, f)
			}
			if f := fresh(sc.SecondDuty); sc.SecondV > f {
				t.Errorf("neighbour %g scores %g, above a fresh profile's %g: not at its own minimum", sc.SecondDuty, sc.SecondV, f)
			}
			if len(at[sc.SecondDuty]) != 4 || len(at[chosen]) != 4 {
				t.Errorf("dynamics at the minima: %v", at)
			}
			sc2, at2 := pr.thresholdProfile(th, w, spans, x, nil)
			if sc != sc2 || !reflect.DeepEqual(at, at2) {
				t.Errorf("two evaluations differ: %+v against %+v", sc, sc2)
			}
		})
	}
}

// TestThresholdProfilePrefersTheBetterNeighbour: with a threshold put one ramp step off its true value, the
// whole-recording profile prefers the neighbour that is the true value by far more than FlatDelta noise
// variances (a negative gap), for the stop duty and for the start duty (G-IN-01).
func TestThresholdProfilePrefersTheBetterNeighbour(t *testing.T) {
	t.Parallel()
	truth := loadFan(t, arcticFile)
	rec := simulate(t, truth, measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	pr := newProblem(rec, 0, truth.Tach.PPR)
	w, x := trueWorking(truth)
	from, to := pr.full()
	sigma2 := pr.noiseVar(pr.sse(w.params(), from, to), from, to)
	for _, c := range []struct {
		th       threshold
		put, own float64
	}{
		{stopThreshold, stepAbove(t, pr.spans, recording.RoleRampDown, truth.MinDuty), truth.MinDuty},
		{startThreshold, stepAbove(t, pr.spans, recording.RoleRampUp, truth.StartDuty), truth.StartDuty},
	} {
		off := c.th.with(w, c.put)
		sc, _ := pr.thresholdProfile(c.th, off, pr.spans, x, nil)
		if math.Abs(sc.SecondDuty-c.own) > 1e-9 {
			t.Errorf("%s put at %g: the best neighbour is %g, want the true %g", c.th.path, c.put, sc.SecondDuty, c.own)
		}
		if gap := (sc.SecondV - sc.BestV) / sigma2; gap > -FlatDelta {
			t.Errorf("%s put at %g: gap %.1f noise variances, want <= -%d (the whole recording prefers the true value)", c.th.path, c.put, gap, FlatDelta)
		}
		id := scanFlat(Ident{Path: c.th.path}, sc, sigma2, true)
		if !id.move || math.Abs(id.moveTo-c.own) > 1e-9 {
			t.Errorf("%s: scanFlat did not ask to move to %g: %+v", c.th.path, c.own, id)
		}
	}
}

// TestFitMovesAThresholdTheWholeRecordingRejects is the end to end of the move: a stop duty (and in a second run
// a start duty) put one ramp step off its true value after stage 6 is moved back by the whole-recording
// judgement, the move is said in a warning with the reason, and the result has the threshold and the provenance
// the fit without the perturbation gives (G-IN-01).
func TestFitMovesAThresholdTheWholeRecordingRejects(t *testing.T) {
	t.Parallel()
	truth := loadFan(t, arcticFile)
	rec := simulate(t, truth, measure.DefaultPlan(), fitSeed, 100*time.Millisecond)
	plain, err := Run(rec, Options{Base: &truth})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		th   threshold
		role string
		own  func(model.Params) float64
	}{
		{stopThreshold, recording.RoleRampDown, func(p model.Params) float64 { return p.MinDuty }},
		{startThreshold, recording.RoleRampUp, func(p model.Params) float64 { return p.StartDuty }},
	} {
		t.Run(c.th.path, func(t *testing.T) {
			t.Parallel()
			put := stepAbove(t, rec.Spans(), c.role, c.own(plain.Params))
			res, err := Run(rec, Options{Base: &truth, afterStage6: func(w *working) { *w = c.th.with(*w, put) }})
			if err != nil {
				t.Fatal(err)
			}
			var moved *Warning
			for i, w := range res.Warnings {
				if w.Code == "threshold_moved" {
					moved = &res.Warnings[i]
				}
			}
			if moved == nil {
				t.Fatalf("no threshold_moved warning; the %s put at %g was kept: %+v", c.th.path, put, res.Warnings)
			}
			if !strings.Contains(moved.Message, "whole recording prefers "+strings.TrimSuffix(c.th.path, ".duty")+" duty") {
				t.Errorf("the warning does not say why: %q", moved.Message)
			}
			if got, want := c.own(res.Params), c.own(plain.Params); math.Abs(got-want) > eps {
				t.Errorf("%s = %g after the move, the fit without the perturbation gives %g", c.th.path, got, want)
			}
			if got, want := provKind(res.Params, c.th.path), provKind(plain.Params, c.th.path); got != want {
				t.Errorf("%s provenance %q after the move, %q without the perturbation", c.th.path, got, want)
			}
			if len(plain.Warnings) != 0 {
				t.Errorf("the unperturbed fit has warnings: %+v", plain.Warnings)
			}
		})
	}
}

// realFit is the fit of the first real recording with the shipped Arctic profile as the base: one run shared by
// the tests of the real thresholds.
var realFit struct {
	once sync.Once
	res  Result
	err  error
}

func fitReal(t *testing.T) Result {
	t.Helper()
	realFit.once.Do(func() {
		rec := readReal(t)
		base := loadFan(t, arcticFile)
		realFit.res, realFit.err = Run(rec, Options{Base: &base})
	})
	if realFit.err != nil {
		t.Fatal(realFit.err)
	}
	return realFit.res
}

// TestRealStopDuty: the first real stop duty (07-FINDINGS "Stop-duty data", D-12). The recording stops the fan
// between the applied 0.0699 and 0.0801 on the ramp down; the fit settles on a stop duty inside that interval
// and the whole recording separates it from the neighbour below by far more than FlatDelta noise variances
// (the gap is both candidates at their own minima, not the optimiser's luck). The provenance is pinned as it
// is: unobservable, not because the scan cannot separate the duty but because the fit's start duty sits on the
// same step (see TestRealStartDuty) and the one-at-a-time probe cannot go up (Identify). Two runs give the same
// result. Since Phase 07.1 the fit replays a recording entered running from the hold at measure.EntryDuty
// (measure.ReplayEntry), and the thresholds pinned here are those of that replay.
func TestRealStopDuty(t *testing.T) {
	t.Parallel()
	res := fitReal(t)
	if res.fittedStop <= 0.06986 || res.fittedStop > 0.08012+eps {
		t.Errorf("the fitted stop duty %g is outside the interval the recording gives, (0.0699, 0.0801]", res.fittedStop)
	}
	if math.IsNaN(res.stopGap) || res.stopGap < FlatDelta {
		t.Errorf("whole-recording stop gap %.1f noise variances, want >= %d: the recording separates the stop duty from the neighbour below", res.stopGap, FlatDelta)
	}
	t.Logf("real stop duty %g, whole-recording gap %.1f noise variances, provenance %s", res.fittedStop, res.stopGap, provKind(res.Params, "stop.duty"))
	pinProvenance(t, res, "stop.duty")

	again, err := Run(readReal(t), Options{Base: ptr(loadFan(t, arcticFile))})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Params, res.Params) || again.stopGap != res.stopGap || again.startGap != res.startGap ||
		!reflect.DeepEqual(again.Identifiability, res.Identifiability) || !reflect.DeepEqual(again.Unobservable, res.Unobservable) {
		t.Errorf("two fits of the same recording differ: stop gap %v and %v, start gap %v and %v", res.stopGap, again.stopGap, res.startGap, again.startGap)
	}
}

// TestRealStartDuty: the same for the start duty. The recording starts the fan at the applied 0.0899 on the
// ramp up (the 0.09 step; 0.0801 has no counts in 6 s). The fit's start duty is one step lower, at the 0.08
// step, and the whole recording prefers it to the 0.09 step by more than FlatDelta noise variances: a slow
// first order spin-up (tau_up 5 s against a fan that is rate limited, F-04) is caught up by starting early.
// That is the model form, not the threshold rule, and it is pinned as it is so a change in either shows. The
// provenance is unobservable (the start duty cannot be probed down against the stop duty it sits on). Since
// Phase 07.1 the fit replays a recording entered running from the hold at measure.EntryDuty
// (measure.ReplayEntry), and the thresholds pinned here are those of that replay.
func TestRealStartDuty(t *testing.T) {
	t.Parallel()
	res := fitReal(t)
	if math.IsNaN(res.startGap) || res.startGap < FlatDelta {
		t.Errorf("whole-recording start gap %.1f noise variances, want >= %d", res.startGap, FlatDelta)
	}
	if res.fittedStart < res.fittedStop-eps {
		t.Errorf("fitted start duty %g is below the stop duty %g", res.fittedStart, res.fittedStop)
	}
	if res.fittedStart > 184.0/2047+eps {
		t.Errorf("the fitted start duty %g is above the applied duty 0.0899 at which the fan runs", res.fittedStart)
	}
	t.Logf("real start duty %g, whole-recording gap %.1f noise variances, provenance %s", res.fittedStart, res.startGap, provKind(res.Params, "start.duty"))
	pinProvenance(t, res, "start.duty")
}

// pinProvenance: a real threshold is unobservable with a reason that names the probe that could not be made,
// and its stand-in is the base's value (D-07); it is never measured while the identifiability entry is flat.
func pinProvenance(t *testing.T, res Result, path string) {
	t.Helper()
	if k := provKind(res.Params, path); k != model.KindUnobservable {
		t.Errorf("%s provenance %q, pinned as unobservable", path, k)
	}
	reason, ok := unobservableReason(res, path)
	if !ok || !strings.Contains(reason, "from one side only") {
		t.Errorf("%s reason %q, want the one-sided probe", path, reason)
	}
	id := byPath(res.Identifiability)[path]
	if !id.Flat || id.Reason != reason {
		t.Errorf("%s identifiability %+v does not carry the finding's reason %q", path, id, reason)
	}
	// the figures of the reason are the deltas printed next to it (one point, round 0).
	for _, v := range []float64{id.DeltaLo, id.DeltaHi} {
		if v != 0 && !strings.Contains(reason, formatDelta(v)) {
			t.Errorf("%s: the reason %q does not carry the identifiability delta %g", path, reason, v)
		}
	}
}

func formatDelta(v float64) string { return fmt.Sprintf("%.3g", v) }

func ptr[T any](v T) *T { return &v }
