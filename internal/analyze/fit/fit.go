// Package fit turns a recording into a schema 2 parameter set (ANLZ-04). It is a pipeline of identifiable
// stages (RESEARCH Pattern 2), each separately testable:
//
//  1. curves: one point per sweep dwell (D-11), the rate over the dwell's own tail (estimate.Tail); a fan
//     that is still turning at the end of a rest never stops (D-10) and gets the floor rpm as the point at
//     duty 0;
//  2. thresholds: the start duty and the stop duty by grid scans over the ramp steps (the objective is
//     piecewise constant between steps, so never a simplex search); none for a fan that never stops;
//  3. dynamics: tau_up, tau_down, coast_tau and the start delay by Nelder-Mead in log space, three starts,
//     through noise-free replay.Run, on 0.5 s count increments;
//  4. the thresholds again with the fitted dynamics, then one more simplex from the best point;
//  5. the noise of a 1 s reading from the steady dwells against the fitted model, and the assembly of the
//     result with the D-07 provenance;
//  6. the stop duty profiled: tau_down and coast_tau are fitted again for each ramp_down candidate near the
//     scan's best, because a slow coast can mimic a wrong stop duty;
//  7. the low ends of both curves from the ramp steps (D-11, decision A5), with the scans and the dynamics
//     run again under the new curves;
//  8. the flatness test of D-10 (Identify): what the recording does not pin down is written unobservable
//     with the base's value (the template's without a base) and a reason, never measured.
//
// In the code stages 7 and 6 run in that order: the ramp steps that count as tails depend on the thresholds,
// the profile on the final curves, and a stop duty the profile moves reads the tails again. There is no
// randomness and no clock: a fit of one recording is always the same result.
//
// fit imports only model, replay and the other analyze packages; never engine or supervisor.
package fit

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// Options configure a Run. Base is the fan file whose unobservable values are copied (D-07); nil means
// none. PPR, when above 0, overrides the pulses per revolution (D-08: otherwise the base's, else 2). Tick
// is the replay's integration step, 0 for 100 ms (D-05: it is not the recording's sample period).
type Options struct {
	Base *model.Params
	PPR  int
	Tick time.Duration
}

// Finding names a value and why a statement about it could not be made.
type Finding struct{ Path, Reason string }

// Warning is something the developer should look at before promoting the fit.
type Warning struct{ Code, Message string }

// Result is a fit: the parameter set with its provenance, which paths were measured and which copied, what
// could not be observed, the warnings, and the final objective and the number of replays it took.
type Result struct {
	Params       model.Params
	Measured     []string
	Copied       []string
	Unobservable []Finding
	Warnings     []Warning
	// Identifiability is the flatness test of every fitted scalar (D-10): how far the objective rises when
	// the value is moved alone; a Flat entry is never in Measured.
	Identifiability []Ident
	Objective       float64
	Evaluations     int

	// stopGap is the whole-recording gap of the stop duty in noise variances (the neighbour's objective less
	// the chosen duty's, over the noise variance): NaN when the stop duty was not judged by the
	// whole-recording profile. Tests read it; it is never part of the fit's JSON.
	stopGap float64
}

// Priors are the generic starting values of the fit and the stand-ins for what a recording cannot tell.
type Priors struct {
	StopDuty, StartDuty, StartDelayS, TauUp, TauDown, CoastTau float64
	PPR                                                        int
}

// Template holds the generic priors: the simplex starts around them and ppr 2 stands in when nothing else
// names one.
var Template = Priors{StopDuty: 0.05, StartDuty: 0.10, StartDelayS: 0.3, TauUp: 1.0, TauDown: 2.5, CoastTau: 5.0, PPR: 2}

// ErrPlan says the recording's plan cannot be fitted: roles it lacks (Missing), or one dwell too short to
// read a value from (Segment, 1-based, with its Role and Dwell), or a curve left with fewer than two points
// (Msg).
type ErrPlan struct {
	Missing []string
	Segment int
	Role    string
	Dwell   time.Duration
	Msg     string
}

// Error names the problem.
func (e *ErrPlan) Error() string {
	switch {
	case len(e.Missing) > 0:
		return "the plan has no " + strings.Join(e.Missing, ", ") + " segment: fit needs sweep_up, sweep_down, ramp_up and ramp_down segments"
	case e.Segment > 0:
		return fmt.Sprintf("segment %d (%s) dwells %s: fit reads a steady value over the end of each top, sweep_up and sweep_down dwell and needs more than %s of it",
			e.Segment, e.Role, e.Dwell, estimate.Settle)
	}
	return e.Msg
}

// requiredRoles are the roles fit reads its curves and thresholds from.
var requiredRoles = []string{recording.RoleSweepUp, recording.RoleSweepDown, recording.RoleRampUp, recording.RoleRampDown}

// The optimiser's budget and box (T-06-09): three starts of two simplex runs, then one more.
const (
	evalBudget  = 400
	tauMin      = 0.05
	tauMax      = 600
	delayMin    = 0.001
	delayMax    = 60
	outOfBox    = 1e300
	nStarts     = 3
	firstScale  = 0.5
	refineScale = 0.15
	simplexTol  = 1e-6
	// looseTol is the relative tolerance of the later stages (6 and 7), which only rank candidates and polish:
	// 1e-4 of an objective near 1000 is 0.1 count^2, far below one noise variance.
	looseTol = 1e-4
	// profileTol ranks stop candidates: 1e-3 of an objective near 1000 is about 1 count^2, still below the 20
	// noise variances (about 9 count^2) the flatness rule asks of a candidate.
	profileTol = 1e-3

	// Stage 6: the stop-duty profile looks at ramp_down duties within profileWindow of the scan's best, each
	// with one simplex run of profileEvals evaluations (T-06-14). Stage 7 refits the dynamics once with
	// tailEvals.
	profileWindow = 0.05
	profileEvals  = 200
	tailEvals     = 400
	// thresholdPasses bounds the repeats of the profile, tails and scans of stages 6 and 7.
	thresholdPasses = 3

	// neverStopsRPM: a rest that still turns faster than this at its end belongs to a fan that never stops.
	neverStopsRPM = 50
)

// startMultipliers scale the Template priors of the three starts.
var startMultipliers = [nStarts]float64{1, 0.4, 2.5}

// Run fits rec. See the package comment for the stages and the file comments of the rounding contract.
func Run(rec *recording.Recording, o Options) (Result, error) {
	spans := rec.Spans()
	var missing []string
	for _, r := range requiredRoles {
		if !slices.ContainsFunc(spans, func(s recording.Span) bool { return s.Role == r }) {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		return Result{}, &ErrPlan{Missing: missing}
	}

	ppr, pprFromBase := Template.PPR, false
	switch {
	case o.PPR > 0:
		ppr = o.PPR
		pprFromBase = o.Base != nil && o.Base.Tach.PPR == o.PPR
	case o.Base != nil && o.Base.Tach.PPR > 0:
		ppr, pprFromBase = o.Base.Tach.PPR, true
	}

	pr := newProblem(rec, o.Tick, ppr)

	// Stage 1. A dwell too short for a window fails here, before any replay.
	upPts, downPts, err := sweepPoints(pr.measured, spans, ppr)
	if err != nil {
		return Result{}, err
	}
	// A fan that is still turning at the end of a rest never stops (D-10): its curves start at duty 0 with
	// the floor rpm and the replay holds that floor below the stop duty.
	floor, hold := neverStops(pr.measured, spans, ppr)
	if hold {
		upPts, downPts = withFloor(upPts, floor), withFloor(downPts, floor)
	}
	pr.upPts, pr.downPts = upPts, downPts
	w := working{
		start: Template.StartDuty, delay: Template.StartDelayS,
		tauUp: Template.TauUp, tauDown: Template.TauDown, coast: Template.CoastTau,
		up: curveOf(upPts), down: curveOf(downPts), hold: hold,
	}
	if len(w.up) < 2 || len(w.down) < 2 {
		return Result{}, &ErrPlan{Msg: fmt.Sprintf("the sweeps give %d up and %d down points above %d rpm; a curve needs 2", len(w.up), len(w.down), minRunningRPM)}
	}

	// Stage 2: thresholds with the template dynamics (a fan that never stops has none).
	var startScan scan
	if !hold {
		if startScan, _, err = scanThresholds(pr, &w, spans); err != nil {
			return Result{}, err
		}
	}

	// Stage 3: dynamics.
	from, to := pr.full()
	apply := func(x []float64) {
		w.tauUp, w.tauDown, w.coast, w.delay = math.Exp(x[0]), math.Exp(x[1]), math.Exp(x[2]), math.Exp(x[3])
	}
	// The three starts are independent, so they run concurrently; each writes its own slot and the best is
	// picked in start order, so the result never depends on scheduling.
	f := pr.dynamics(w, from, to)
	type outcome struct {
		x []float64
		f float64
	}
	var outs [nStarts]outcome
	var wg sync.WaitGroup
	for i, m := range startMultipliers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x0 := []float64{
				math.Log(Template.TauUp * m), math.Log(Template.TauDown * m), math.Log(Template.CoastTau * m),
				math.Log(math.Max(Template.StartDelayS*m, delayMin)),
			}
			x, fx, _ := NelderMead(f, x0, firstScale, evalBudget, simplexTol)
			outs[i] = outcome{x, fx}
		}()
	}
	wg.Wait()
	bestX, bestF := outs[0].x, outs[0].f
	for _, o := range outs[1:] {
		if o.f < bestF {
			bestX, bestF = o.x, o.f
		}
	}
	apply(bestX)

	// Stage 4: thresholds with the fitted dynamics, then one more simplex.
	var stopScan scan
	// stopWhole: stopScan is the whole-recording profile of stage 6, not a grid scan.
	var stopWhole bool
	if !hold {
		if startScan, stopScan, err = scanThresholds(pr, &w, spans); err != nil {
			return Result{}, err
		}
	}
	f = pr.dynamics(w, from, to)
	bestF = f(bestX) // the best start's value under the rescanned thresholds
	if x, fx, _ := NelderMead(f, bestX, refineScale, evalBudget, simplexTol); fx < bestF {
		bestX, bestF = x, fx
	}
	apply(bestX)

	if !hold {
		// Stage 7: the low ends of both curves from the ramp steps (D-11, decision A5), then the dynamics are
		// fitted once more so the taus match the final curves. The steps that count depend on the thresholds
		// and the thresholds on the curves, so the grid scans are run again under the new curves; when they
		// move, the pass is repeated (at most thresholdPasses in all).
		refit := func() {
			f = pr.dynamics(w, from, to)
			bestF = f(bestX)
			if x, fx, _ := NelderMead(f, bestX, refineScale, tailEvals, looseTol); fx < bestF {
				bestX, bestF = x, fx
			}
			apply(bestX)
		}
		tails := func() bool {
			nw := pr.shape(w)
			if slices.Equal(nw.up, w.up) && slices.Equal(nw.down, w.down) {
				return false
			}
			w = nw
			refit()
			return true
		}
		scanStart, scanStop := w.start, w.stop
		for pass := 1; tails() && pass < thresholdPasses; pass++ {
			c := w
			sS, sP, err := scanThresholds(pr, &c, spans)
			startScan, stopScan = sS, sP
			if err != nil || (c.start == scanStart && c.stop == scanStop) {
				break
			}
			w.start, w.stop = c.start, c.stop
			scanStart, scanStop = c.start, c.stop
		}

		// Stage 6: the stop duty profiled. A wrong stop duty can hide in the taus (a slow coast mimics a low
		// regulated target), so tau_down and coast_tau are fitted again for each ramp_down candidate near the
		// scan's best; the scan's result stands unless a candidate has a lower objective. A moved stop duty
		// moves the ramp steps that count as tails, so those are read again.
		//
		// That selection judges the candidates over stopRange only. The range leaves out the stop test and the
		// steps that pin coast_tau and tau_down, so two candidates can tie there (Arctic seed 33: 759 against
		// 759) although the whole recording separates them by 112 noise variances. The flatness rule of the
		// stop duty therefore reads the evidence of stopProfileWhole, run once the final stop duty and
		// dynamics are settled; the selection, and so every fitted number, is unchanged.
		var cands scan
		var moved bool
		var optima map[float64][]float64
		w, bestX, moved, cands, optima = pr.profileStop(w, spans, bestX)
		if !math.IsInf(cands.SecondV, 1) {
			stopScan = cands
		}
		if moved {
			apply(bestX)
			if !tails() {
				refit()
			}
		}
		if !math.IsInf(cands.SecondV, 1) {
			if whole := pr.stopProfileWhole(w, spans, bestX, optima); !math.IsInf(whole.SecondV, 1) {
				stopScan, stopWhole = whole, true
			}
		}
	}

	// Stage 5: the noise of a 1 s reading from the steady dwells, against the fitted model.
	noise, noiseOK := noiseRPM(pr.measured, pr.replayed(w.params()), spans, ppr)

	// Stage 8: what the recording cannot tell is unobservable (D-10).
	unobs := map[string]string{}
	if hold {
		const why = "a fan that never stops has no start or coast to observe"
		for _, path := range []string{"start.duty", "start.delay_s", "dynamics.coast_tau_s"} {
			unobs[path] = why
		}
	}
	// A flat value is replaced by its stand-in, and the fit is tested again at the stand-ins: a coast that
	// only mattered because of a stop duty the recording cannot see is not observed either, and a start duty
	// that looked untestable only because that stop duty sat next to it is. So the flat set is recomputed
	// from scratch at every round (never-stops values stay) until it repeats; if it oscillates the union of
	// the last two rounds is used, the conservative answer.
	fixed := maps.Clone(unobs)
	var res Result
	var ids []Ident
	stopGap := math.NaN()
	prev := ""
	for round := 0; round < len(model.ValuePaths); round++ {
		res = assemble(rec, o, w.standIn(o, unobs), ppr, pprFromBase, noise, noiseOK, unobs)
		var sigma2 float64
		ids, sigma2 = identify(pr, res.Params)
		for i, id := range ids {
			switch {
			case id.Path == "start.duty" && !hold:
				ids[i] = scanFlat(id, startScan, sigma2, false)
			case id.Path == "stop.duty" && !hold:
				ids[i] = scanFlat(id, stopScan, sigma2, stopWhole)
				if stopWhole {
					stopGap = (stopScan.SecondV - stopScan.BestV) / sigma2
				}
			}
		}
		next := maps.Clone(fixed)
		for _, id := range ids {
			if id.Flat {
				if _, ok := next[id.Path]; !ok {
					next[id.Path] = id.Reason
				}
			}
		}
		key := fmt.Sprint(slices.Sorted(maps.Keys(next)))
		if key == prev {
			break
		}
		if round == len(model.ValuePaths)-1 { // oscillating: keep everything flagged so far
			maps.Copy(next, unobs)
		}
		prev, unobs = key, next
		if round == 0 && len(next) == len(fixed) {
			break // nothing was flat: no stand-in changes the fit
		}
	}
	res = assemble(rec, o, w.standIn(o, unobs), ppr, pprFromBase, noise, noiseOK, unobs)
	for i, id := range ids { // a value that is unobservable is flat, whatever its entry at the stand-in said
		if reason, ok := unobs[id.Path]; ok && !id.Flat {
			ids[i].Flat, ids[i].Reason = true, reason
		}
	}
	res.Identifiability = ids
	res.stopGap = stopGap
	res.Objective, res.Evaluations = bestF, int(pr.evals.Load())
	return res, nil
}

// dynamics is the objective of stage 3 over [from, to]: the four dynamics values in log space (tau_up,
// tau_down, coast_tau, start delay) with everything else of w fixed. A point outside the box is worth
// outOfBox (T-06-09).
func (pr *problem) dynamics(w working, from, to int64) func([]float64) float64 {
	return func(x []float64) float64 {
		t := [4]float64{math.Exp(x[0]), math.Exp(x[1]), math.Exp(x[2]), math.Exp(x[3])}
		if t[0] < tauMin || t[0] > tauMax || t[1] < tauMin || t[1] > tauMax || t[2] < tauMin || t[2] > tauMax ||
			t[3] < delayMin || t[3] > delayMax {
			return outOfBox
		}
		c := w
		c.tauUp, c.tauDown, c.coast, c.delay = t[0], t[1], t[2], t[3]
		return pr.sse(c.params(), from, to)
	}
}

// profileStop is stage 6: for every ramp_down duty within profileWindow of w.stop (and above 0), tau_down
// and coast_tau are fitted again by one simplex run of profileEvals evaluations from x with that duty as
// the stop duty, over the range the stop duty is judged over (stopRange), where the candidates differ. The
// candidates run concurrently into index-ordered slots, so scheduling never changes the result. The scan's
// result is kept unless a candidate has a lower objective than the scan's own under x; then the new stop
// duty and taus are returned and moved reports true (the caller fits the dynamics over the whole recording
// again). The returned scan holds the profiled objective of every candidate (the best and the next) over
// stopRange; it decides the selection only, because two candidates can tie there although the whole
// recording separates them (see stopProfileWhole). optima holds each candidate's dynamics vector (where its
// simplex ended) by duty: the starting points of stopProfileWhole.
func (pr *problem) profileStop(w working, spans []recording.Span, x []float64) (out working, bx []float64, moved bool, sc scan, optima map[float64][]float64) {
	from, to := pr.stopRange(spans)
	duties := pr.stopCandidates(w, spans)
	type cand struct {
		x []float64
		f float64
	}
	outs := make([]cand, len(duties))
	var wg sync.WaitGroup
	for i, d := range duties {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := w
			c.stop = d
			// Only tau_down and coast_tau trade against a stop duty (the decay below it); tau_up and the
			// delay stay where the fit put them, which halves the dimension and the evaluations.
			full := pr.dynamics(c, from, to)
			with := func(y []float64) []float64 { return []float64{x[0], y[0], y[1], x[3]} }
			y, fi, _ := NelderMead(func(y []float64) float64 { return full(with(y)) }, []float64{x[1], x[2]}, refineScale, profileEvals, profileTol)
			outs[i] = cand{with(y), fi}
		}()
	}
	wg.Wait()
	sc = newScan()
	optima = make(map[float64][]float64, len(duties))
	best := -1
	for i, d := range duties {
		optima[d] = outs[i].x
		if sc.offer(d, outs[i].f) {
			best = i
		}
	}
	if best >= 0 && duties[best] != w.stop && outs[best].f < pr.dynamics(w, from, to)(x) {
		w.stop = duties[best]
		return w, outs[best].x, true, sc, optima
	}
	return w, x, false, sc, optima
}

// stopCandidates is the ramp_down duties the stop-duty profile admits for w: above 0, at most the start
// duty, within profileWindow of w.stop, and leaving a loadable down curve.
func (pr *problem) stopCandidates(w working, spans []recording.Span) []float64 {
	var duties []float64
	for _, d := range rampDuties(spans, recording.RoleRampDown) {
		c := w
		c.stop = d
		if d > 0 && d <= w.start && math.Abs(d-w.stop) <= profileWindow+1e-9 && c.validDown() {
			duties = append(duties, d)
		}
	}
	return duties
}

// stopProfileWhole is the evidence of the stop duty's flatness rule (D-10): a profile over the whole
// recording. The chosen stop duty w.stop is scored over the whole recording at the dynamics the fit writes
// (x). Each ramp_down candidate directly below and directly above it (those profileStop admits) is fitted
// again, tau_down and coast_tau only with tau_up and the delay held at x, by one simplex run of profileEvals
// evaluations over the whole recording, from its stage-6 optimum in optima (x without one). The returned scan
// has the chosen duty as BestDuty and the neighbour with the lower whole-recording objective as SecondDuty.
// When that neighbour is lower than the chosen duty, SecondV < BestV and the gap is negative: the whole
// recording prefers the neighbour, and scanFlat calls the stop duty flat. SecondV is +Inf without a
// neighbour; the caller then keeps the earlier evidence.
//
// Why the whole recording: stage 6 judges the candidates over stopRange, which leaves out the stop test and
// the steps that pin coast_tau and tau_down. There two candidates can tie exactly (Arctic seed 33, 759 against
// 759: the objective is a sum of squared whole-pulse differences) although the whole recording separates
// them by 112 noise variances. Only the adjacent duties are re-fitted (assumption A-W1-ADJ): over 40 fits
// (Arctic and fan2, seeds 21 to 40) the smallest whole-recording gap was always at an adjacent duty, and the
// two neighbours cost about 2 s of CPU per fit against 9 s for every candidate of the window. The candidates
// run concurrently into index-ordered slots, so scheduling never changes the result.
func (pr *problem) stopProfileWhole(w working, spans []recording.Span, x []float64, optima map[float64][]float64) scan {
	from, to := pr.full()
	var below, above float64
	var hasBelow, hasAbove bool
	for _, d := range pr.stopCandidates(w, spans) {
		switch {
		case d < w.stop && (!hasBelow || d > below):
			below, hasBelow = d, true
		case d > w.stop && (!hasAbove || d < above):
			above, hasAbove = d, true
		}
	}
	var duties []float64
	if hasBelow {
		duties = append(duties, below)
	}
	if hasAbove {
		duties = append(duties, above)
	}
	vals := make([]float64, len(duties))
	var wg sync.WaitGroup
	for i, d := range duties {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := w
			c.stop = d
			start := x
			if o, ok := optima[d]; ok {
				start = o
			}
			full := pr.dynamics(c, from, to)
			with := func(y []float64) []float64 { return []float64{x[0], y[0], y[1], x[3]} }
			_, fi, _ := NelderMead(func(y []float64) float64 { return full(with(y)) }, []float64{start[1], start[2]}, refineScale, profileEvals, profileTol)
			vals[i] = fi
		}()
	}
	wg.Wait()
	sc := newScan()
	sc.BestDuty, sc.BestV = w.stop, pr.dynamics(w, from, to)(x)
	for i, d := range duties {
		if vals[i] < sc.SecondV {
			sc.SecondDuty, sc.SecondV = d, vals[i]
		}
	}
	return sc
}

// scanFlat folds the scan rule of D-10 into the one-at-a-time entry of a threshold: when the best candidate
// beats the next by less than FlatDelta noise variances (or the next is the better one), the recording cannot
// separate the two and the threshold is flat. whole says sc is the whole-recording profile of the stop duty
// (stopProfileWhole), which has its own wording; otherwise sc is a grid scan.
func scanFlat(id Ident, sc scan, sigma2 float64, whole bool) Ident {
	if id.Flat || math.IsInf(sc.SecondV, 1) || sc.SecondV-sc.BestV >= FlatDelta*sigma2 {
		return id
	}
	id.Flat = true
	gap := (sc.SecondV - sc.BestV) / sigma2
	if whole {
		id.Reason = fmt.Sprintf("the recording cannot separate stop duty %g from %g even with tau_down and coast_tau re-fitted to the whole recording: the objective differs by %.3g noise variances (< %d)",
			sc.BestDuty, sc.SecondDuty, gap, FlatDelta)
		return id
	}
	id.Reason = fmt.Sprintf("the ramp cannot separate duty %g from %g: the fit objective differs by %.3g noise variances (< %d)",
		sc.BestDuty, sc.SecondDuty, gap, FlatDelta)
	return id
}

// scanThresholds runs the two grid scans of stage 2: the start duty, then the stop duty under it.
func scanThresholds(pr *problem, w *working, spans []recording.Span) (startScan, stopScan scan, err error) {
	w.stop = 0
	w.start, startScan = pr.scanStart(*w, spans)
	stop, ok, stopScan := pr.scanStop(*w, spans)
	if !ok {
		return startScan, stopScan, &ErrPlan{Msg: fmt.Sprintf("no ramp_down duty in (0, %g] leaves a down curve of 2 points; the stop duty cannot be fitted", w.start)}
	}
	w.stop = stop
	return startScan, stopScan, nil
}

// neverStops reports whether the fan was still turning at the end of the first rest after the last sweep_down
// dwell: the rate over the last 10 s of that rest (as far as the dwell allows) is above 50 rpm and not
// decaying, so a long coast that is merely not over yet is not taken for a floor. floor is the rate over
// the last 5 s of the rest.
func neverStops(c estimate.Counts, spans []recording.Span, ppr int) (floor float64, ok bool) {
	last := -1
	for i, s := range spans {
		if s.Role == recording.RoleSweepDown {
			last = i
		}
	}
	for i := last + 1; last >= 0 && i < len(spans); i++ {
		s := spans[i]
		if s.Role != recording.RoleRest {
			continue
		}
		win, okw := estimate.Tail(s.From, s.To, 10*time.Second)
		if !okw {
			return 0, false
		}
		mid := win.From + (win.To-win.From)/2
		all, ok0 := estimate.Rate(c, win.From, win.To, ppr)
		first, ok1 := estimate.Rate(c, win.From, mid, ppr)
		second, ok2 := estimate.Rate(c, mid, win.To, ppr)
		if !ok0 || !ok1 || !ok2 || all <= neverStopsRPM || second < 0.9*first {
			return 0, false
		}
		tail, okt := estimate.Tail(s.From, s.To, tailNominal)
		if !okt {
			return 0, false
		}
		floor, ok = estimate.Rate(c, tail.From, tail.To, ppr)
		return floor, ok && floor > 0
	}
	return 0, false
}

// withFloor adds the floor rpm as the point at duty 0, replacing a point there, and keeps the list sorted.
func withFloor(pts []point, rpm float64) []point {
	out := []point{{0, rpm}}
	for _, p := range pts {
		if p.duty > 0 {
			out = append(out, p)
		}
	}
	return out
}

// standIn is w with the value of every path of unobs replaced by the stand-in a copy of the base (or, without
// one, the template) gives: an unobservable value keeps the base's number and is never a guess presented as
// a measurement. The start duty stays at or above the stop duty, as the loader demands.
func (w working) standIn(o Options, unobs map[string]string) working {
	b := o.Base
	pick := func(base, tmpl float64) float64 {
		if b != nil && base > 0 {
			return base
		}
		return tmpl
	}
	for path := range unobs {
		switch path {
		case "stop.duty":
			w.stop = Template.StopDuty
			if b != nil {
				w.stop = b.MinDuty
			}
		case "start.duty":
			w.start = Template.StartDuty
			if b != nil {
				w.start = b.StartDuty
			}
		case "start.delay_s":
			w.delay = Template.StartDelayS
			if b != nil {
				w.delay = b.StartDelay.Seconds()
			}
		case "dynamics.tau_up_s":
			w.tauUp = pick(bTau(b, func(p *model.Params) float64 { return p.TauUp }), Template.TauUp)
		case "dynamics.tau_down_s":
			w.tauDown = pick(bTau(b, func(p *model.Params) float64 { return p.TauDown }), Template.TauDown)
		case "dynamics.coast_tau_s":
			base := bTau(b, func(p *model.Params) float64 { return p.CoastTau })
			if base <= 0 {
				base = bTau(b, func(p *model.Params) float64 { return p.TauDown }) // schema 1: coast follows tau_down
			}
			w.coast = pick(base, Template.CoastTau)
		}
	}
	if w.start < w.stop {
		if _, stopFixed := unobs["stop.duty"]; stopFixed {
			w.stop = w.start
		} else {
			w.start = w.stop
		}
	}
	return w
}

func bTau(b *model.Params, get func(*model.Params) float64) float64 {
	if b == nil {
		return 0
	}
	return get(b)
}

// noiseRPM is the standard deviation of the noise in a 1 s reading (A10). Over the spans of at least 14 s
// whose last 8 s average at least 100 rpm, it takes the eight non-overlapping 1 s window rates of those 8 s
// and subtracts the rates the fitted model replays over the same windows, which removes the slow settling
// of the fan after the step into the dwell (a tau of 4 s is still moving 7 s later); the variance of what is
// left is pooled about each span's mean (sum of squared deviations over sum of n-1), less the variance of
// the count quantisation of the two series, q^2/3 with q = 60/ppr (each count carries a rounding of
// variance 1/12 pulse^2, a window difference has two of them, the measured and the replayed series are
// independent), and rounded to 0.1 rpm. ok is false without such a span.
func noiseRPM(measured, replayed estimate.Counts, spans []recording.Span, ppr int) (rpm float64, ok bool) {
	const minDwell, tail = 14 * time.Second, 8 * time.Second
	var ss, dof float64
	for _, s := range spans {
		if time.Duration(s.To-s.From)*time.Microsecond < minDwell {
			continue
		}
		start := s.To - tail.Microseconds()
		if mean, okm := estimate.Rate(measured, start, s.To, ppr); !okm || mean < 100 {
			continue
		}
		grid := estimate.Grid(start, s.To, time.Second, time.Second)
		got, want := estimate.Series(measured, grid, ppr), estimate.Series(replayed, grid, ppr)
		var d []float64
		for i := range got {
			if !math.IsNaN(got[i]) && !math.IsNaN(want[i]) {
				d = append(d, got[i]-want[i])
			}
		}
		if len(d) < 2 {
			continue
		}
		var m float64
		for _, x := range d {
			m += x / float64(len(d))
		}
		for _, x := range d {
			ss += (x - m) * (x - m)
		}
		dof += float64(len(d) - 1)
	}
	if dof == 0 {
		return 0, false
	}
	q := 60 / float64(ppr)
	v := math.Max(ss/dof-q*q/3, 0)
	return roundTo(math.Sqrt(v), 1), true
}

// roundTo rounds x half away from zero to a number of decimals; the division (not a multiplication by
// the step) keeps 0.3 as 0.3 and not 0.30000000000000004.
func roundTo(x float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(x*p) / p
}

// pprWarning is the D-08 check: the ratio of the fitted maximum rpm to the base's ref_rpm beyond 1.5 either
// way (strictly) is the symptom of a wrong ppr. The comparison is made without a division, so exactly 1.5
// and 1/1.5 are inside.
func pprWarning(maxRPM, refRPM float64) (Warning, bool) {
	if maxRPM*2 > refRPM*3 || maxRPM*3 < refRPM*2 {
		return Warning{Code: "ppr_suspect", Message: fmt.Sprintf("fitted max rpm %g is %.3gx the base ref_rpm %g: check tach.ppr",
			maxRPM, maxRPM/refRPM, refRPM)}, true
	}
	return Warning{}, false
}

// PPRWarning is the D-08 check for callers outside the fit (the report): the fitted maximum rpm over the
// base's ref_rpm beyond 1.5 either way, as pprWarning decides it.
func PPRWarning(maxRPM, refRPM float64) (Warning, bool) { return pprWarning(maxRPM, refRPM) }

// assemble builds the Result from the working values: the rounding contract (rpm to whole, taus and delay
// to 0.001 s, noise to 0.1 rpm, duties exact), the D-07 provenance, D-27 (no base: no [datasheet]), the
// [measured] record of the recording and the D-08 warning.
func assemble(rec *recording.Recording, o Options, w working, ppr int, pprFromBase bool, noise float64, noiseOK bool, unobs map[string]string) Result {
	base := o.Base
	down := downAbove(w.down, w.stop)
	if len(down) < 2 { // a stand-in stop duty can sit above the measured down points
		down = slices.Clone(w.down)
	}
	p := model.Params{
		Schema: 2, MinDuty: w.stop, StartDuty: w.start, BelowMin: w.belowMin(),
		TauUp: roundTo(w.tauUp, 3), TauDown: roundTo(w.tauDown, 3), CoastTau: roundTo(w.coast, 3),
		StartDelay: time.Duration(math.Round(roundTo(w.delay, 3) * 1e9)),
		Curve:      model.Curves{Up: slices.Clone(w.up), Down: down},
		Tach:       model.TachParams{PPR: ppr, NoiseRPM: roundTo(noise, 1)},
		Measured: &model.Measured{
			Date: rec.Header.Date, Board: rec.Header.Board, ESPHome: rec.Header.ESPHome,
			RecordingSHA256: rec.SHA256, Tolerance: "unverified",
		},
	}
	p.MinRPM = math.Min(p.Curve.Up.Min(), p.Curve.Down.Min())
	p.MaxRPM = math.Max(p.Curve.Up.Max(), p.Curve.Down.Max())
	if base != nil {
		p.Name = base.Name
		p.Sources = maps.Clone(base.Sources)
		if base.Datasheet != nil {
			d := *base.Datasheet
			p.Datasheet = &d
		}
	} else {
		p.Name = "fan-analyze fit " + rec.SHA256[:12]
	}

	baseProv := map[string]model.ProvEntry{}
	if base != nil {
		for _, e := range base.Provenance {
			baseProv[e.Path] = e
		}
	}
	prov := map[string]model.ProvEntry{}
	var res Result
	for _, path := range []string{"stop.duty", "start.duty", "start.delay_s", "dynamics.tau_up_s", "dynamics.tau_down_s",
		"dynamics.coast_tau_s", "curve.up", "curve.down"} {
		if reason, flat := unobs[path]; flat {
			prov[path] = model.ProvEntry{Path: path, Kind: model.KindUnobservable}
			res.Unobservable = append(res.Unobservable, Finding{path, reason})
			continue
		}
		prov[path] = model.ProvEntry{Path: path, Kind: model.KindMeasured}
	}
	switch {
	case noiseOK:
		prov["tach.noise_rpm"] = model.ProvEntry{Path: "tach.noise_rpm", Kind: model.KindMeasured}
	default:
		prov["tach.noise_rpm"] = model.ProvEntry{Path: "tach.noise_rpm", Kind: model.KindUnobservable}
		res.Unobservable = append(res.Unobservable, Finding{"tach.noise_rpm", "no dwell of 14 s or more at 100 rpm or above to read the noise from; 0 written"})
	}
	if pprFromBase {
		e, ok := baseProv["tach.ppr"]
		if !ok {
			e = model.ProvEntry{Kind: model.KindAssumed}
		}
		e.Path = "tach.ppr"
		prov["tach.ppr"] = e
		res.Copied = append(res.Copied, "tach.ppr")
	} else {
		prov["tach.ppr"] = model.ProvEntry{Path: "tach.ppr", Kind: model.KindUnobservable}
		res.Unobservable = append(res.Unobservable, Finding{"tach.ppr", fmt.Sprintf("ppr is not observable from pulse counts; %d assumed (D-08)", ppr)})
	}
	for _, path := range []string{"datasheet.airflow_m3h", "datasheet.power_w", "datasheet.ref_rpm"} {
		if p.Datasheet == nil {
			res.Unobservable = append(res.Unobservable, Finding{path, "not observable from tach counts on Rev 3.3; give --base to copy it"})
			continue
		}
		e, ok := baseProv[path]
		if !ok {
			e = model.ProvEntry{Kind: model.KindAssumed}
		}
		e.Path = path
		prov[path] = e
		res.Copied = append(res.Copied, path)
	}
	prov["measured.tolerance"] = model.ProvEntry{Path: "measured.tolerance", Kind: model.KindAssumed}
	for _, path := range model.ValuePaths {
		e, ok := prov[path]
		if !ok {
			continue
		}
		p.Provenance = append(p.Provenance, e)
		if e.Kind == model.KindMeasured {
			res.Measured = append(res.Measured, path)
		}
	}
	// Registry order for the copied paths and the findings too, so the result never depends on the code path.
	byPath := func(a, b string) int { return slices.Index(model.ValuePaths, a) - slices.Index(model.ValuePaths, b) }
	slices.SortFunc(res.Copied, byPath)
	slices.SortFunc(res.Unobservable, func(a, b Finding) int { return byPath(a.Path, b.Path) })

	if p.Datasheet != nil {
		if warn, bad := pprWarning(p.MaxRPM, p.Datasheet.RefRPM); bad {
			warn.Message += fmt.Sprintf(" (%d used)", ppr)
			res.Warnings = append(res.Warnings, warn)
		}
	}
	res.Params = p
	return res
}
