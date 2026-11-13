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
	up, down                     model.Curve
}

// downAbove is the down curve without its points below duty.
func downAbove(c model.Curve, duty float64) model.Curve {
	return slices.DeleteFunc(slices.Clone(c), func(p model.Point) bool { return p.Duty < duty })
}

// params is the candidate fan the objective replays: schema 2 values as the loader would derive them.
func (w working) params() model.Params {
	down := downAbove(w.down, w.stop)
	p := model.Params{
		Name: "fit candidate", Schema: 2, MinDuty: w.stop, StartDuty: w.start, BelowMin: "stop",
		TauUp: w.tauUp, TauDown: w.tauDown, CoastTau: w.coast,
		StartDelay: time.Duration(math.Round(w.delay * 1e9)),
		Curve:      model.Curves{Up: w.up, Down: down},
		MinRPM:     math.Min(w.up.Min(), minOrInf(down)),
		MaxRPM:     math.Max(w.up.Max(), down.Max()),
	}
	return p
}

func minOrInf(c model.Curve) float64 {
	if len(c) == 0 {
		return math.Inf(1)
	}
	return c.Min()
}

// validDown reports whether the candidate keeps enough down points for a loadable curve.
func (w working) validDown() bool { return len(downAbove(w.down, w.stop)) >= 2 }

// rampDuties is the distinct duties of the spans of role, ascending.
func rampDuties(spans []recording.Span, role string) []float64 {
	var out []float64
	for _, s := range spans {
		if s.Role == role && !slices.Contains(out, s.Duty) {
			out = append(out, s.Duty)
		}
	}
	slices.Sort(out)
	return out
}

// scanStart is the start duty of stage 2: the ramp_up span duty (at or above the current stop duty) whose
// replay of the recording up to the end of the ramp_up block matches the counts best. The objective is
// piecewise constant between ramp steps, so a grid scan over the steps, never a simplex search. The lowest
// duty wins a tie.
func (pr *problem) scanStart(w working, spans []recording.Span) float64 {
	var end int64
	for _, s := range spans {
		if s.Role == recording.RoleRampUp {
			end = max(end, s.To)
		}
	}
	from, _ := pr.full()
	best, bestV := w.start, math.Inf(1)
	for _, d := range rampDuties(spans, recording.RoleRampUp) {
		if d < w.stop {
			continue
		}
		c := w
		c.start = d
		if v := pr.sse(c.params(), from, end); v < bestV {
			best, bestV = d, v
		}
	}
	return best
}

// scanStop is the stop duty of stage 2: the ramp_down span duty in (0, start] whose replay matches the
// counts best from the first sweep_down dwell to the end of the rest after the ramp_down block. A candidate
// drops the down-curve points below it, so a coasting dwell can never stand in for a steady one. The lowest
// duty wins a tie. ok is false when no candidate leaves a loadable curve.
func (pr *problem) scanStop(w working, spans []recording.Span) (stop float64, ok bool) {
	from, to := pr.full()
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
	bestV := math.Inf(1)
	for _, d := range rampDuties(spans, recording.RoleRampDown) {
		if d <= 0 || d > w.start {
			continue
		}
		c := w
		c.stop = d
		if !c.validDown() {
			continue
		}
		if v := pr.sse(c.params(), from, to); v < bestV {
			stop, bestV, ok = d, v, true
		}
	}
	return stop, ok
}
