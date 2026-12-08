package fit

import (
	"math"
	"slices"
	"sort"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// tailNominal is the nominal length of the window a dwell's steady value is read over (the last 5 s);
// estimate.Tail clamps it to the dwell.
const tailNominal = 5 * time.Second

// minRunningRPM: a dwell that reads less than this is a stopped or coasting fan, not a point of the
// duty to rpm curve.
const minRunningRPM = 60

// point is one dwell: the commanded duty and the steady rpm read over the tail of the dwell.
type point struct{ duty, rpm float64 }

// sweepPoints is stage 1 of the fit (D-11): one point per dwell. The up points come from the sweep_up
// spans; the down points from the top span and the sweep_down spans. A point is the span's duty and the
// rate over estimate.Tail(span.From, span.To, 5 s), so every point is measured inside its own dwell: a 3 s
// dwell is read over its own last 2 s. A top, sweep_up or sweep_down span for which Tail has no window (a
// dwell of 1 s or less) is an *ErrPlan naming that segment. Equal duties are averaged, points below 60 rpm
// are dropped (the fan is stopped or coasting) and each list is sorted by duty. The rpm is not rounded and
// not yet made monotone.
func sweepPoints(c estimate.Counts, spans []recording.Span, ppr int) (up, down []point, err error) {
	type acc struct {
		sum float64
		n   int
	}
	ups, downs := map[float64]*acc{}, map[float64]*acc{}
	for _, s := range spans {
		var into map[float64]*acc
		switch s.Role {
		case recording.RoleSweepUp:
			into = ups
		case recording.RoleTop, recording.RoleSweepDown:
			into = downs
		default:
			continue
		}
		w, ok := estimate.Tail(s.From, s.To, tailNominal)
		if !ok {
			return nil, nil, &ErrPlan{Segment: s.Seg + 1, Role: s.Role, Dwell: time.Duration(s.To-s.From) * time.Microsecond}
		}
		r, ok := estimate.Rate(c, w.From, w.To, ppr)
		if !ok {
			continue
		}
		a := into[s.Duty]
		if a == nil {
			a = &acc{}
			into[s.Duty] = a
		}
		a.sum += r
		a.n++
	}
	list := func(m map[float64]*acc) []point {
		var out []point
		for d, a := range m {
			if r := a.sum / float64(a.n); r >= minRunningRPM {
				out = append(out, point{d, r})
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].duty < out[j].duty })
		return out
	}
	return list(ups), list(downs), nil
}

// isotonic is the pool-adjacent-violators fit of xs: the non-decreasing sequence closest to xs in least
// squares, equal weights.
func isotonic(xs []float64) []float64 {
	type block struct {
		sum float64
		n   int
	}
	var bs []block
	for _, x := range xs {
		bs = append(bs, block{x, 1})
		for len(bs) > 1 {
			a, b := bs[len(bs)-2], bs[len(bs)-1]
			if a.sum/float64(a.n) <= b.sum/float64(b.n) {
				break
			}
			bs = append(bs[:len(bs)-2], block{a.sum + b.sum, a.n + b.n})
		}
	}
	out := make([]float64, 0, len(xs))
	for _, b := range bs {
		for i := 0; i < b.n; i++ {
			out = append(out, b.sum/float64(b.n))
		}
	}
	return out
}

// curveOf makes the curve of points: isotonic in rpm, rpm rounded to whole rpm (decision ROUND).
func curveOf(pts []point) model.Curve {
	rpm := make([]float64, len(pts))
	for i, p := range pts {
		rpm[i] = p.rpm
	}
	rpm = isotonic(rpm)
	c := make(model.Curve, len(pts))
	for i, p := range pts {
		c[i] = model.Point{Duty: p.duty, RPM: math.Round(rpm[i])}
	}
	return c
}

// working is the parameter set the stages refine. up and down are the fitted curves in full; the stop duty
// decides which down points a candidate keeps (Pitfall 2: a dwell below the stop duty is a decaying coast,
// not a steady point).
type working struct {
	stop, start                  float64
	delay, tauUp, tauDown, coast float64 // seconds
	tau2                         float64 // seconds; 0 is one lag
	lagExp                       float64 // dynamics.lag_speed_exp; 0 is lags independent of speed
	up, down                     model.Curve
	hold                         bool // a fan that never stops: it replays with below_min "hold" and has no thresholds
}

// downAbove is the down curve without its points below duty.
func downAbove(c model.Curve, duty float64) model.Curve {
	return slices.DeleteFunc(slices.Clone(c), func(p model.Point) bool { return p.Duty < duty })
}

// params is the candidate fan the objective replays: schema 2 values as the loader would derive them.
func (w working) params() model.Params {
	down := downAbove(w.down, w.stop)
	p := model.Params{
		Name: "fit candidate", Schema: 2, MinDuty: w.stop, StartDuty: w.start, BelowMin: w.belowMin(),
		TauUp: w.tauUp, TauDown: w.tauDown, CoastTau: w.coast, Tau2: w.tau2, LagSpeedExp: w.lagExp,
		StartDelay: time.Duration(math.Round(w.delay * 1e9)),
		Curve:      model.Curves{Up: w.up, Down: down},
		MinRPM:     math.Min(w.up.Min(), minOrInf(down)),
		MaxRPM:     math.Max(w.up.Max(), down.Max()),
	}
	return p
}

// belowMin is the plant's rule below the stop duty: a fan that never stops holds its floor rpm.
func (w working) belowMin() string {
	if w.hold {
		return "hold"
	}
	return "stop"
}

func minOrInf(c model.Curve) float64 {
	if len(c) == 0 {
		return math.Inf(1)
	}
	return c.Min()
}

// validDown reports whether the candidate keeps enough down points for a loadable curve.
func (w working) validDown() bool { return len(downAbove(w.down, w.stop)) >= 2 }

// rampDuties is the threshold each distinct ramp step of role stands for, ascending. A candidate threshold "at
// step d" means that the fan's state at the step is decided by the duty the board applied there: the replay
// compares the applied duty (Span.CmdDuty, k/2047 on an 11-bit board) with the threshold, so a threshold of
// the plan duty 0.09 against an applied 0.08989 would be on the wrong side and the step would not start the
// fan (Phase 7, 07-FINDINGS "Stop-duty data"). The candidate is therefore min(plan duty, lowest applied duty
// of the steps at that duty): the plan duty itself when the board applied it exactly or above (a simulated
// board, every recording of Phase 6), the applied duty when it was applied below.
func rampDuties(spans []recording.Span, role string) []float64 {
	lowest := map[float64]float64{}
	for _, s := range spans {
		if s.Role != role {
			continue
		}
		d := min(s.Duty, s.CmdDuty)
		if cur, ok := lowest[s.Duty]; !ok || d < cur {
			lowest[s.Duty] = d
		}
	}
	out := make([]float64, 0, len(lowest))
	for _, d := range lowest {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

// scanStart is the start duty of stage 2: the ramp_up span duty (at or above the current stop duty) whose
// replay of the recording up to the end of the ramp_up block matches the counts best. The objective is
// piecewise constant between ramp steps, so a grid scan over the steps, never a simplex search. The lowest
// duty wins a tie.
func (pr *problem) scanStart(w working, spans []recording.Span) (float64, scan) {
	var end int64
	for _, s := range spans {
		if s.Role == recording.RoleRampUp {
			end = max(end, s.To)
		}
	}
	from, _ := pr.full()
	best := w.start
	sc := newScan()
	for _, d := range rampDuties(spans, recording.RoleRampUp) {
		if d < w.stop {
			continue
		}
		c := w
		c.start = d
		v := pr.sse(c.params(), from, end)
		if sc.offer(d, v) {
			best = d
		}
	}
	return best, sc
}

// scanStop is the stop duty of stage 2: the ramp_down span duty in (0, start] whose replay matches the
// counts best from the first sweep_down dwell to the end of the rest after the ramp_down block. A candidate
// drops the down-curve points below it, so a coasting dwell can never stand in for a steady one. The lowest
// duty wins a tie. ok is false when no candidate leaves a loadable curve.
func (pr *problem) scanStop(w working, spans []recording.Span) (stop float64, ok bool, sc scan) {
	from, to := pr.stopRange(spans)
	sc = newScan()
	for _, d := range rampDuties(spans, recording.RoleRampDown) {
		if d <= 0 || d > w.start {
			continue
		}
		c := w
		c.stop = d
		if !c.validDown() {
			continue
		}
		if sc.offer(d, pr.sse(c.params(), from, to)) {
			stop, ok = d, true
		}
	}
	return stop, ok, sc
}

// stopRange is the range the stop duty is judged over: from the first sweep_down dwell to the end of the rest
// after the ramp_down block (or the end of the block without one); the whole recording when that is empty.
func (pr *problem) stopRange(spans []recording.Span) (from, to int64) {
	from, to = pr.full()
	for _, s := range spans { // from the first sweep_down dwell
		if s.Role == recording.RoleSweepDown {
			from = s.From
			break
		}
	}
	lastRamp := -1
	for i, s := range spans {
		if s.Role == recording.RoleRampDown {
			lastRamp = i
		}
	}
	if lastRamp >= 0 { // to the end of the rest after the ramp_down block
		to = spans[lastRamp].To
		if lastRamp+1 < len(spans) && spans[lastRamp+1].Role == recording.RoleRest {
			to = spans[lastRamp+1].To
		}
	}
	if from >= to {
		from, to = pr.full()
	}
	return from, to
}

// scan is what a threshold grid scan saw: the best candidate and the next best, for the flatness rule of
// D-10 (a threshold whose best candidate beats the next by less than FlatDelta noise variances is not
// identified).
type scan struct {
	BestDuty, BestV, SecondDuty, SecondV float64
}

func newScan() scan { return scan{BestV: math.Inf(1), SecondV: math.Inf(1)} }

// offer adds a candidate and reports whether it became the best. A candidate that only ties the best is not
// better, so the first (lowest) duty wins a tie and the tied one is the second.
func (s *scan) offer(duty, v float64) bool {
	switch {
	case v < s.BestV:
		s.SecondDuty, s.SecondV = s.BestDuty, s.BestV
		s.BestDuty, s.BestV = duty, v
		return true
	case v < s.SecondV:
		s.SecondDuty, s.SecondV = duty, v
	}
	return false
}

// rampTail is the nominal length of the window a ramp step is read over (stage 7): the last 3 s of its 6 s,
// clamped to the step by estimate.Tail.
const rampTail = 3 * time.Second

// rampStep is the duty step of the default plan's ramps.
const rampStep = 0.01

// shape is stage 7 (D-11, decision A5): the curves of w with the low ends taken from the ramp steps. Each
// ramp step is a 6 s dwell of the plan, so the curve below the first sweep dwell comes from the steps instead
// of a flat extrapolation. The up curve gets the ramp_up steps with duty >= start + 0.01 (inclusive, with a
// float tolerance, so the step one ramp step above the start is admitted; the step that contains the start
// is skipped, its spin-up is unsettled) and below the lowest up point of the sweeps; the down curve the
// ramp_down steps with duty >= stop + 0.01 and below the lowest down point. The curves belong to the
// thresholds they were built for. They are not rebuilt per stop candidate: the steps below a candidate would
// then enter the curve as running points and a coasting fan would look like one that never stopped. A fan that
// never stops keeps its curves.
func (pr *problem) shape(w working) working {
	if w.hold {
		return w
	}
	w.up = curveOf(pr.withTails(recording.RoleRampUp, w.start, pr.upPts))
	w.down = curveOf(pr.withTails(recording.RoleRampDown, w.stop, pr.downPts))
	return w
}

// withTails is pts plus one point per ramp step of role whose duty is at least threshold + 0.01 and below the
// lowest duty of pts: the rate over estimate.Tail(step, 3 s). A step without a window or below minRunningRPM
// adds none, equal duties are averaged, and the list stays sorted by duty.
func (pr *problem) withTails(role string, threshold float64, pts []point) []point {
	below := math.Inf(1)
	for _, p := range pts {
		if p.duty > 0 {
			below = math.Min(below, p.duty)
		}
	}
	type acc struct {
		sum float64
		n   int
	}
	m := map[float64]*acc{}
	for _, s := range pr.spans {
		if s.Role != role || s.Duty < threshold+rampStep-1e-9 || s.Duty >= below {
			continue
		}
		w, ok := estimate.Tail(s.From, s.To, rampTail)
		if !ok {
			continue
		}
		r, ok := estimate.Rate(pr.measured, w.From, w.To, pr.ppr)
		if !ok || r < minRunningRPM {
			continue
		}
		a := m[s.Duty]
		if a == nil {
			a = &acc{}
			m[s.Duty] = a
		}
		a.sum += r
		a.n++
	}
	out := slices.Clone(pts)
	for d, a := range m {
		out = append(out, point{d, a.sum / float64(a.n)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].duty < out[j].duty })
	return out
}
