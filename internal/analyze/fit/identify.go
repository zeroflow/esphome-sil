package fit

import (
	"fmt"
	"math"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// Ident is the identifiability of one fitted value (D-10): how far the fit objective rises, in noise
// variances, when the value is moved alone to either side of the fitted optimum. A Flat value is one the
// recording does not pin down; fit never writes it as measured.
type Ident struct {
	Path             string
	DeltaLo, DeltaHi float64
	Flat             bool
	Reason           string

	// move and moveTo: the whole-recording profile of a duty threshold prefers the neighbour moveTo by
	// FlatDelta noise variances or more (G-IN-01); fit moves the threshold there and fits again.
	move   bool
	moveTo float64
}

// FlatDelta is the flatness threshold in noise variances (decision FLAT20): about twice the 99.9 % point of
// a chi-square variable with one degree of freedom (10.8), RESEARCH Finding 7.
const FlatDelta = 20

// The probe: each value is moved alone by these steps (RESEARCH Finding 7).
const (
	probeTau    = 2.0  // taus times 0.5 and times 2
	probeDelay  = 0.3  // seconds
	probeLagExp = 0.2  // lag_speed_exp minus and plus
	probeDuty   = 0.03 // start and stop duty
)

// pulseVar is the variance of one 0.5 s count increment that quantisation alone explains: a count differs
// from the truth by a rounding of 1/12 pulse^2 at each end of a window; the floor keeps sigma^2 positive on a
// noise-free recording.
const pulseVar = 1.0 / 12

// Identify is the flatness test of D-10 at the parameters p, a fit of rec at ppr pulses per revolution: the
// seven scalars (stop and start duty, start delay, tau_up, tau_down, coast_tau, tau2; for a fan that never
// stops only start delay and the four taus, because it has neither threshold) are each moved alone, to 0.5 and
// 2 times (taus), by -0.3 s and +0.3 s (delay), by -0.03 and +0.03 (duties), clamped to the loader's ranges
// (tau2 to the fit's 0.05..10 s) and to start >= stop, and the rise of the objective the optimiser minimised, in noise variances
// sigma^2 = max(minimum / windows, 1/12), is reported. The entries are in model.ValuePaths order.
//
// A tau or the delay is flat when max(DeltaLo, DeltaHi) < FlatDelta. A duty threshold must be bracketed from
// both sides: it is flat when min(DeltaLo, DeltaHi) < FlatDelta, because a ramp that stops above the stop
// duty (or never reaches the start duty) bounds the threshold from one side only. A side that the clamp left
// where it was (a stop duty equal to the start duty cannot go up) has not been tested, so that threshold is
// reported flat too: the honest, conservative answer.
func Identify(rec *recording.Recording, p model.Params, ppr int) ([]Ident, error) {
	if len(rec.Samples) < 2 || len(rec.Cmds) == 0 {
		return nil, fmt.Errorf("the recording has no samples to test the fit against")
	}
	pr := newProblem(rec, 0, ppr)
	pr.tau2 = p.Tau2 > 0          // a two-lag fan's tau2 is tested too
	pr.lagExp = p.LagSpeedExp > 0 // and a speed-dependent lag's exponent
	ids, _ := identify(pr, p)
	return ids, nil
}

// noiseVar is sigma^2 of the objective at its minimum.
func (pr *problem) noiseVar(min float64, from, to int64) float64 {
	n := 0
	for _, d := range pr.windowsOf(from, to).dN {
		if !math.IsNaN(d) {
			n++
		}
	}
	if n == 0 {
		return pulseVar
	}
	return math.Max(min/float64(n), pulseVar)
}

// identify runs the probe on pr. The objective is the whole recording's, as the optimiser's last stage.
func identify(pr *problem, p model.Params) ([]Ident, float64) {
	from, to := pr.full()
	hold := p.BelowMin == "hold"
	min := pr.sse(p, from, to)
	sigma2 := pr.noiseVar(min, from, to)

	var out []Ident
	add := func(path string, duty bool, cur, lo, hi float64, set func(q *model.Params, v float64), unit func(float64) string) {
		id := Ident{Path: path}
		var moved [2]bool
		for i, v := range [2]float64{lo, hi} {
			if v == cur {
				continue // the clamp left it where it was: nothing was tested on this side
			}
			moved[i] = true
			q := p.Clone()
			set(&q, v)
			d := (pr.sse(q, from, to) - min) / sigma2
			if i == 0 {
				id.DeltaLo = d
			} else {
				id.DeltaHi = d
			}
		}
		switch {
		case duty:
			id.Flat = !moved[0] || !moved[1] || id.DeltaLo < FlatDelta || id.DeltaHi < FlatDelta
		default:
			id.Flat = math.Max(id.DeltaLo, id.DeltaHi) < FlatDelta
		}
		if id.Flat {
			id.Reason = fmt.Sprintf("the recording does not constrain %s: moving it to %s or %s changes the fit objective by %.3g and %.3g noise variances (< %d)",
				path, unit(lo), unit(hi), id.DeltaLo, id.DeltaHi, FlatDelta)
			if duty {
				id.Reason = fmt.Sprintf("the recording bounds %s from one side only: moving it to %s or %s changes the fit objective by %.3g and %.3g noise variances (< %d on a side)",
					path, unit(lo), unit(hi), id.DeltaLo, id.DeltaHi, FlatDelta)
			}
		}
		out = append(out, id)
	}
	num := func(v float64) string { return fmt.Sprintf("%.4g", v) }
	secs := func(v float64) string { return fmt.Sprintf("%.4g s", v) }
	clampTau := func(v float64) float64 { return math.Min(math.Max(v, tauMin), tauMax) }

	if !hold {
		stop, start := p.MinDuty, p.StartDuty
		add("stop.duty", true, stop, math.Max(stop-probeDuty, 0), math.Min(stop+probeDuty, start),
			func(q *model.Params, v float64) {
				q.MinDuty = v
				q.Curve.Down = downAbove(q.Curve.Down, v)
			}, num)
		add("start.duty", true, start, math.Max(start-probeDuty, stop), math.Min(start+probeDuty, 1),
			func(q *model.Params, v float64) { q.StartDuty = v }, num)
	}
	delay := p.StartDelay.Seconds()
	add("start.delay_s", false, delay, math.Max(delay-probeDelay, 0), math.Min(delay+probeDelay, delayMax),
		func(q *model.Params, v float64) { q.StartDelay = time.Duration(math.Round(v * 1e9)) }, secs)
	add("dynamics.tau_up_s", false, p.TauUp, clampTau(p.TauUp*0.5), clampTau(p.TauUp*probeTau),
		func(q *model.Params, v float64) { q.TauUp = v }, secs)
	add("dynamics.tau_down_s", false, p.TauDown, clampTau(p.TauDown*0.5), clampTau(p.TauDown*probeTau),
		func(q *model.Params, v float64) { q.TauDown = v }, secs)
	add("dynamics.coast_tau_s", false, p.CoastTau, clampTau(p.CoastTau*0.5), clampTau(p.CoastTau*probeTau),
		func(q *model.Params, v float64) { q.CoastTau = v }, secs)
	if pr.tau2 {
		clampTau2 := func(v float64) float64 { return math.Min(math.Max(v, tau2Min), tau2Max) }
		add("dynamics.tau2_s", false, p.Tau2, clampTau2(p.Tau2*0.5), clampTau2(p.Tau2*probeTau),
			func(q *model.Params, v float64) { q.Tau2 = v }, secs)
	}
	if pr.lagExp {
		k := p.LagSpeedExp
		add("dynamics.lag_speed_exp", false, k, math.Max(k-probeLagExp, lagExpMin), math.Min(k+probeLagExp, lagExpMax),
			func(q *model.Params, v float64) { q.LagSpeedExp = v }, num)
	}
	return out, sigma2
}
