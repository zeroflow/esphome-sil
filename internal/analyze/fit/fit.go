// Package fit turns a recording into a schema 2 parameter set (ANLZ-04). It is a pipeline of identifiable
// stages (RESEARCH Pattern 2), each separately testable:
//
//  1. curves: one point per sweep dwell (D-11), the rate over the dwell's own tail (estimate.Tail), made
//     monotone by isotonic regression;
//  2. thresholds: the start duty and the stop duty by grid scans over the ramp steps (the objective is
//     piecewise constant between steps, so never a simplex search);
//  3. dynamics: tau_up, tau_down, coast_tau and the start delay by Nelder-Mead in log space, three starts,
//     through noise-free replay.Run, on 0.5 s count increments;
//  4. the thresholds again with the fitted dynamics, then one more simplex from the best point;
//  5. the noise of a 1 s reading from the steady dwells, and the assembly of the result with the D-07
//     provenance.
//
// The later stages of plan 06-06 (the stop-duty profile, ramp-step tails for the low ends, the flatness test
// of D-10 and the never-stops path) hook into this pipeline without changing its shape. There is no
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
}

// Priors are the generic starting values of the fit and the stand-ins for what a recording cannot tell.
type Priors struct {
	StartDuty, StartDelayS, TauUp, TauDown, CoastTau float64
	PPR                                              int
}

// Template holds the generic priors: the simplex starts around them and ppr 2 stands in when nothing else
// names one.
var Template = Priors{StartDuty: 0.10, StartDelayS: 0.3, TauUp: 1.0, TauDown: 2.5, CoastTau: 5.0, PPR: 2}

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
	w := working{
		start: Template.StartDuty, delay: Template.StartDelayS,
		tauUp: Template.TauUp, tauDown: Template.TauDown, coast: Template.CoastTau,
		up: curveOf(upPts), down: curveOf(downPts),
	}
	if len(w.up) < 2 || len(w.down) < 2 {
		return Result{}, &ErrPlan{Msg: fmt.Sprintf("the sweeps give %d up and %d down points above %d rpm; a curve needs 2", len(w.up), len(w.down), minRunningRPM)}
	}

	// Stage 2: thresholds with the template dynamics.
	if err := scanThresholds(pr, &w, spans); err != nil {
		return Result{}, err
	}

	// Stage 3: dynamics.
	from, to := pr.full()
	objective := func(w working) func([]float64) float64 {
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
	apply := func(x []float64) {
		w.tauUp, w.tauDown, w.coast, w.delay = math.Exp(x[0]), math.Exp(x[1]), math.Exp(x[2]), math.Exp(x[3])
	}
	// The three starts are independent, so they run concurrently; each writes its own slot and the best is
	// picked in start order, so the result never depends on scheduling.
	f := objective(w)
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
	if err := scanThresholds(pr, &w, spans); err != nil {
		return Result{}, err
	}
	f = objective(w)
	bestF = f(bestX) // the best start's value under the rescanned thresholds
	if x, fx, _ := NelderMead(f, bestX, refineScale, evalBudget, simplexTol); fx < bestF {
		bestX, bestF = x, fx
	}
	apply(bestX)

	noise, noiseOK := noiseRPM(pr.measured, spans, ppr)
	res := assemble(rec, o, w, ppr, pprFromBase, noise, noiseOK)
	res.Objective, res.Evaluations = bestF, int(pr.evals.Load())
	return res, nil
}

// scanThresholds runs the two grid scans of stage 2: the start duty, then the stop duty under it.
func scanThresholds(pr *problem, w *working, spans []recording.Span) error {
	w.stop = 0
	w.start = pr.scanStart(*w, spans)
	stop, ok := pr.scanStop(*w, spans)
	if !ok {
		return &ErrPlan{Msg: fmt.Sprintf("no ramp_down duty in (0, %g] leaves a down curve of 2 points; the stop duty cannot be fitted", w.start)}
	}
	w.stop = stop
	return nil
}

// noiseRPM is the standard deviation of the noise in a 1 s reading (A10): over the spans of at least 14 s
// whose last 8 s average at least 100 rpm, the eight non-overlapping 1 s window rates of those 8 s; the
// variance pooled about each span's mean (sum of squared deviations over sum of n-1), less the variance of
// the count quantisation q^2/6 with q = 60/ppr, rounded to 0.1 rpm. ok is false without such a span.
func noiseRPM(c estimate.Counts, spans []recording.Span, ppr int) (rpm float64, ok bool) {
	const minDwell, tail = 14 * time.Second, 8 * time.Second
	var ss, dof float64
	for _, s := range spans {
		if time.Duration(s.To-s.From)*time.Microsecond < minDwell {
			continue
		}
		start := s.To - tail.Microseconds()
		if mean, okm := estimate.Rate(c, start, s.To, ppr); !okm || mean < 100 {
			continue
		}
		rates := estimate.Series(c, estimate.Grid(start, s.To, time.Second, time.Second), ppr)
		if len(rates) < 2 || slices.ContainsFunc(rates, math.IsNaN) {
			continue
		}
		var m float64
		for _, r := range rates {
			m += r / float64(len(rates))
		}
		for _, r := range rates {
			ss += (r - m) * (r - m)
		}
		dof += float64(len(rates) - 1)
	}
	if dof == 0 {
		return 0, false
	}
	q := 60 / float64(ppr)
	v := math.Max(ss/dof-q*q/6, 0)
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

// assemble builds the Result from the working values: the rounding contract (rpm to whole, taus and delay
// to 0.001 s, noise to 0.1 rpm, duties exact), the D-07 provenance, D-27 (no base: no [datasheet]), the
// [measured] record of the recording and the D-08 warning.
func assemble(rec *recording.Recording, o Options, w working, ppr int, pprFromBase bool, noise float64, noiseOK bool) Result {
	base := o.Base
	p := model.Params{
		Schema: 2, MinDuty: w.stop, StartDuty: w.start, BelowMin: "stop",
		TauUp: roundTo(w.tauUp, 3), TauDown: roundTo(w.tauDown, 3), CoastTau: roundTo(w.coast, 3),
		StartDelay: time.Duration(math.Round(roundTo(w.delay, 3) * 1e9)),
		Curve:      model.Curves{Up: slices.Clone(w.up), Down: downAbove(w.down, w.stop)},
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
