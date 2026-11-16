package compare

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// The method constants of the metrics. They are how a metric is measured, not how strict it is, so they are
// never part of a tolerance and never tuned (D-30).
const (
	// windowLen and windowStride are the rms window: 1 s long, advancing 0.5 s (D-14).
	windowLen    = time.Second
	windowStride = 500 * time.Millisecond
	// tailNominal is the steady window at the end of a dwell: its last 5 s, clamped by estimate.Tail.
	tailNominal = 5 * time.Second
	// t90Window and t90Stride are the window the step response is read with.
	t90Window = 2 * time.Second
	t90Stride = 100 * time.Millisecond
	// latencyPulses is how many pulses count as the fan having started (start_latency, start_duty).
	latencyPulses = 3
	// stopDropRatio: a ramp_down step whose 5 s tail rate is below this fraction of the previous step's is
	// the first step the fan coasts (decision DUTY-DETECT; a regulated 0.01 step changes the rate by 3 to 8 %).
	stopDropRatio = 0.8
	// dutyResolution rounds a duty difference to 1e-6, so two 0.01 ramp steps are exactly the literal 0.02.
	dutyResolution = 1e6
	// settleS is how long after a command a window is left out of rms_windowed.
	settleS = 1.0
	// biasMinRPM: steady points below this replay rpm are left out of the bias (a relative error of a
	// near-zero rate is noise).
	biasMinRPM = 100.0
)

// reasonNoWindow is the t90Of reason for a dwell too short to hold a window.
const reasonNoWindow = "a dwell of 1 s or less holds no tail window"

// reasonOutside is the t90Of reason for tail windows that lie outside the recorded counts (no step was read).
const reasonOutside = "the tail windows lie outside the recorded counts"

// fmtDuty formats a duty for a metric name.
func fmtDuty(d float64) string { return strconv.FormatFloat(d, 'f', -1, 64) }

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// scorer collects the metrics and skips of one verdict.
type scorer struct {
	tol     Tolerance
	rep     RepeatInfo
	m, r    estimate.Counts
	ppr     int
	fan     model.Params
	spans   []recording.Span
	cmds    []recording.Cmd
	metrics []Metric
	skipped []Skip
	seen    map[string]int
}

// unique makes a metric name unique within the verdict: a plan file that repeats a duty gets "_2", "_3".
func (s *scorer) unique(name string) string {
	if s.seen == nil {
		s.seen = map[string]int{}
	}
	s.seen[name]++
	if n := s.seen[name]; n > 1 {
		return fmt.Sprintf("%s_%d", name, n)
	}
	return name
}

// skip lists a metric that cannot be computed.
func (s *scorer) skip(name, reason string) {
	s.skipped = append(s.skipped, Skip{Name: s.unique(name), Reason: reason})
}

// add scores one metric: the limit is max(floor, k x rep) and a metric whose numbers are not finite is
// skipped instead of emitted (a NaN is not JSON).
func (s *scorer) add(name, unit string, value, floor, k, rep float64, near bool) {
	if !finite(value) || !finite(floor) || !finite(k*rep) {
		s.skip(name, "the value is not finite")
		return
	}
	limit, pass := Score(value, floor, k, rep)
	s.metrics = append(s.metrics, Metric{
		Name: s.unique(name), Value: value, Limit: limit, Floor: floor, K: k, Repeatability: rep,
		Unit: unit, Pass: pass, NearThreshold: near,
	})
}

// steadyPoint is one scored sweep dwell: the measured and replayed tail rates, its direction and whether it
// was threshold-adjacent (D-31).
type steadyPoint struct {
	Up, Near bool
	M, R     float64
}

// run computes every metric in the verdict's fixed order: per-span metrics in span order, then the bias,
// the direct duty comparisons, the duty rms and the windowed rms.
func (s *scorer) run() {
	var pts []steadyPoint
	step := 0
	for i, sp := range s.spans {
		switch sp.Role {
		case recording.RoleSweepUp, recording.RoleSweepDown:
			if p, ok := s.steady(sp); ok {
				pts = append(pts, p)
			}
		case recording.RoleStep:
			step++
			if i > 0 {
				s.t90(s.spans[i-1], sp, step)
			}
		case recording.RoleStart:
			if i > 0 && s.spans[i-1].Duty == 0 {
				s.latency(sp)
			}
		}
	}
	s.bias(pts, true)
	s.bias(pts, false)
	s.startDuty()
	s.stopDuty()
	s.dutyRMS(recording.RoleRampUp, "start_duty_rms")
	s.dutyRMS(recording.RoleRampDown, "stop_duty_rms")
	s.rmsWindowed()
}

// tailRate is the rate over the shared tail window of a span; NaN when the span has none.
func tailRate(c estimate.Counts, sp recording.Span, nominal time.Duration, ppr int) float64 {
	w, ok := estimate.Tail(sp.From, sp.To, nominal)
	if !ok {
		return math.NaN()
	}
	v, ok := estimate.Rate(c, w.From, w.To, ppr)
	if !ok {
		return math.NaN()
	}
	return v
}

// steady scores one sweep dwell: the 5 s tail rate of the measured and the replayed counts. A point within
// ThresholdMargin of the verified fan's own threshold is scored with the relaxed D-31 limit; no point is ever
// skipped for its duty.
func (s *scorer) steady(sp recording.Span) (steadyPoint, bool) {
	up := sp.Role == recording.RoleSweepUp
	dir, thr := "down", s.fan.MinDuty
	if up {
		dir, thr = "up", s.fan.StartDuty
	}
	name := "steady_" + dir + "_" + fmtDuty(sp.Duty)
	if _, ok := estimate.Tail(sp.From, sp.To, tailNominal); !ok {
		s.skip(name, reasonNoWindow)
		return steadyPoint{}, false
	}
	m, r := tailRate(s.m, sp, tailNominal, s.ppr), tailRate(s.r, sp, tailNominal, s.ppr)
	if !finite(m) || !finite(r) {
		s.skip(name, "the tail window lies outside the recorded counts")
		return steadyPoint{}, false
	}
	t := s.tol.Steady
	near := math.Abs(sp.Duty-thr) <= t.ThresholdMargin+1e-9
	floor, k := math.Max(t.FloorRPM, t.FloorRel*r), t.K
	if near {
		floor, k = math.Max(t.NearFloorRPM, t.NearFloorRel*r), t.NearK
	}
	s.add(name, "rpm", math.Abs(m-r), floor, k, s.rep.Steady, near)
	return steadyPoint{Up: up, Near: near, M: m, R: r}, true
}

// steadyBias is the mean signed relative error (m - r) / r of the points of one direction that are not
// threshold-adjacent and whose replay rate reaches biasMinRPM (decision D31-RULE), the mean replay rate of
// those points and their number. Value is the signed mean; the metric takes its magnitude.
func steadyBias(pts []steadyPoint, up bool) (value, meanR float64, n int) {
	var sum, sumR float64
	for _, p := range pts {
		if p.Up != up || p.Near || p.R < biasMinRPM {
			continue
		}
		sum += (p.M - p.R) / p.R
		sumR += p.R
		n++
	}
	if n == 0 {
		return 0, 0, 0
	}
	return sum / float64(n), sumR / float64(n), n
}

func (s *scorer) bias(pts []steadyPoint, up bool) {
	dir := "down"
	if up {
		dir = "up"
	}
	name := "steady_bias_" + dir
	v, meanR, n := steadyBias(pts, up)
	if n == 0 {
		s.skip(name, "no sweep point of this direction lies outside the threshold margin at "+
			strconv.FormatFloat(biasMinRPM, 'f', -1, 64)+" rpm or more")
		return
	}
	t := s.tol.SteadyBias
	s.add(name, "fraction", math.Abs(v), t.FloorRel, t.K, s.rep.Steady/meanR, false)
}

// t90Of is the time for the rate to cover 90 % of a step, from the start of the step span sp to the middle of
// the first 2 s window (0.1 s stride) whose rate has crossed L0 + 0.9 (L1 - L0), where L0 and L1 are the 2 s tail
// rates of the span before and of sp. It also returns the step L1 - L0 in rpm. reason is "" when t90 is valid.
func t90Of(c estimate.Counts, prev, sp recording.Span, ppr int) (t90, step float64, reason string) {
	wp, ok0 := estimate.Tail(prev.From, prev.To, t90Window)
	ws, ok1 := estimate.Tail(sp.From, sp.To, t90Window)
	if !ok0 || !ok1 {
		return 0, 0, reasonNoWindow
	}
	l0, ok0 := estimate.Rate(c, wp.From, wp.To, ppr)
	l1, ok1 := estimate.Rate(c, ws.From, ws.To, ppr)
	if !ok0 || !ok1 {
		return 0, 0, reasonOutside
	}
	step = l1 - l0
	level := l0 + 0.9*step
	half := t90Window.Microseconds() / 2
	for _, w := range estimate.Grid(sp.From, sp.To, t90Window, t90Stride) {
		v, ok := estimate.Rate(c, w.From, w.To, ppr)
		if !ok {
			continue
		}
		if (step > 0 && v >= level) || (step < 0 && v <= level) {
			return float64(w.To-half-sp.From) / 1e6, step, ""
		}
	}
	return 0, step, "the rate never reaches 90 % of the step"
}

// t90 scores the 90 % rise time of one step span. A step the replay moves by less than MinStepRPM is not a
// t90 measurement and is not scored, but it is listed in the verdict's skipped with the replay's step and the
// limit, so no step of a plan disappears silently (F-06).
func (s *scorer) t90(prev, sp recording.Span, ord int) {
	name := fmt.Sprintf("t90_step%d_%s_%s", ord, fmtDuty(prev.Duty), fmtDuty(sp.Duty))
	tm, _, reasonM := t90Of(s.m, prev, sp, s.ppr)
	tr, stepR, reasonR := t90Of(s.r, prev, sp, s.ppr)
	if reasonR == reasonNoWindow {
		s.skip(name, reasonR)
		return
	}
	if reasonR != reasonOutside && math.Abs(stepR) < s.tol.T90.MinStepRPM {
		s.skip(name, fmt.Sprintf("the replay moves %.0f rpm, under t90.min_step_rpm %.0f", math.Abs(stepR), s.tol.T90.MinStepRPM))
		return
	}
	switch {
	case reasonR != "":
		s.skip(name, "replay: "+reasonR)
	case reasonM != "":
		s.skip(name, "recording: "+reasonM)
	default:
		t := s.tol.T90
		s.add(name, "s", math.Abs(tm-tr), math.Max(t.FloorS, t.FloorRel*tr), t.K, s.rep.T90, false)
	}
}

// countAt is the count at t; before the first sample it is the first count (a recording's counter need not
// start at 0 and its first sample comes one period after the first command).
func countAt(c estimate.Counts, t int64) (float64, bool) {
	if len(c.T) == 0 {
		return 0, false
	}
	if t < c.T[0] {
		return c.N[0], true
	}
	return c.At(t)
}

// increase is the number of pulses in [from, to].
func increase(c estimate.Counts, from, to int64) (float64, bool) {
	n0, ok0 := countAt(c, from)
	n1, ok1 := countAt(c, to)
	if !ok0 || !ok1 {
		return 0, false
	}
	return n1 - n0, true
}

// latencyOf is the time in seconds from `from` until the count has risen by latencyPulses, interpolated
// linearly between the two sample times that enclose it; false when it does not within [from, to].
func latencyOf(c estimate.Counts, from, to int64) (float64, bool) {
	n0, ok := countAt(c, from)
	if !ok {
		return 0, false
	}
	pt, pn := from, n0
	for i, t := range c.T {
		if t <= from {
			continue
		}
		if t > to {
			break
		}
		if c.N[i]-n0 >= latencyPulses {
			f := (n0 + latencyPulses - pn) / (c.N[i] - pn)
			return (float64(pt) + f*float64(t-pt) - float64(from)) / 1e6, true
		}
		pt, pn = t, c.N[i]
	}
	return 0, false
}

// latency scores the time to the first latencyPulses pulses of a start from rest. A series that never
// reaches them in the span cannot be compared and the metric is skipped (the steady and rms metrics see
// such a fan).
func (s *scorer) latency(sp recording.Span) {
	const name = "start_latency"
	lm, okm := latencyOf(s.m, sp.From, sp.To)
	lr, okr := latencyOf(s.r, sp.From, sp.To)
	switch {
	case !okm && !okr:
		s.skip(name, "neither series reaches 3 pulses in the start segment")
	case !okm:
		s.skip(name, "the recording does not reach 3 pulses in the start segment")
	case !okr:
		s.skip(name, "the replay does not reach 3 pulses in the start segment")
	default:
		// start_latency has no repeatability of its own: the repeat block holds no start from rest, and the
		// other starts of a recording run at different duties, so they are not repeats. Its limit is
		// floor_s alone (k = 0, repeatability 0, as the duty metrics). The t90 class is the noise of another
		// quantity and must not stand in for it (WR-03).
		s.add(name, "s", math.Abs(lm-lr), s.tol.StartLatency.FloorS, 0, 0, false)
	}
}

// startDuty is the duty at which the fan starts on the ramp_up segments (D-28): the duty of the first
// ramp_up span whose count rises by latencyPulses (counts are noise-free before a start). running reports
// that the fan still turns in the tail window (estimate.Tail, tailNominal) of the span before the first
// ramp_up, so the start is not a start from rest and the duty is that of the first ramp_up span; a span with
// no tail window is judged on the whole span. A fan that enters that span from the 100 % the board holds
// before segment 0 (D-18, the preflight of D-19) and stops inside it is a start from rest: its fail-safe
// pulses lie before the tail window and never count (F-01). The same rule serves the measured and the
// replayed series. has is false when the plan has no ramp_up segment. A fan that never starts on the ramp
// counts as one ramp step above the top duty.
func startDuty(c estimate.Counts, spans []recording.Span) (duty float64, running, has bool) {
	first := -1
	var ups []recording.Span
	for i, sp := range spans {
		if sp.Role == recording.RoleRampUp {
			if first < 0 {
				first = i
			}
			ups = append(ups, sp)
		}
	}
	if first < 0 {
		return 0, false, false
	}
	if first > 0 {
		p := spans[first-1]
		from, to := p.From, p.To
		if w, ok := estimate.Tail(p.From, p.To, tailNominal); ok {
			from, to = w.From, w.To
		}
		if inc, ok := increase(c, from, to); ok && inc >= latencyPulses {
			return ups[0].Duty, true, true
		}
	}
	for _, sp := range ups {
		if inc, ok := increase(c, sp.From, sp.To); ok && inc >= latencyPulses {
			return sp.Duty, false, true
		}
	}
	step := 0.01
	if n := len(ups); n >= 2 {
		step = ups[n-1].Duty - ups[n-2].Duty
	}
	return ups[len(ups)-1].Duty + step, false, true
}

// stopDuty is the duty at which the fan stops regulating on the ramp_down segments (D-28): the duty of the
// last span before the first span whose 5 s tail rate is below stopDropRatio times the previous span's (the
// fan coasts instead of following the curve), or 0 when no span drops. dropped reports whether one did; has is
// false when the plan has no ramp_down segment. A span without a tail window is left out of the comparison.
func stopDuty(c estimate.Counts, spans []recording.Span, ppr int) (duty float64, dropped, has bool) {
	prevRate, prevDuty, havePrev := 0.0, 0.0, false
	for _, sp := range spans {
		if sp.Role != recording.RoleRampDown {
			continue
		}
		has = true
		rate := tailRate(c, sp, tailNominal, ppr)
		if !finite(rate) {
			continue
		}
		if havePrev && prevRate > 0 && rate < stopDropRatio*prevRate {
			return prevDuty, true, true
		}
		prevRate, prevDuty, havePrev = rate, sp.Duty, true
	}
	return 0, false, has
}

// dutyValue is the direct comparison of two detected duties: their difference rounded to 1e-6, so two ramp
// steps of 0.01 are exactly the float64 nearest 0.02 whatever the float error of the duties.
func dutyValue(a, b float64) float64 {
	return math.Round(math.Abs(a-b)*dutyResolution) / dutyResolution
}

func (s *scorer) startDuty() {
	const name = "start_duty"
	dm, runM, has := startDuty(s.m, s.spans)
	dr, runR, _ := startDuty(s.r, s.spans)
	switch {
	case !has:
		s.skip(name, "the plan has no ramp_up segments")
	case runM && runR:
		s.skip(name, "the fan is running before the ramp_up")
	default:
		t := s.tol.Duty
		s.add(name, "duty", dutyValue(dm, dr), t.Floor, t.K, 0, false)
	}
}

func (s *scorer) stopDuty() {
	const name = "stop_duty"
	dm, dropM, has := stopDuty(s.m, s.spans, s.ppr)
	dr, dropR, _ := stopDuty(s.r, s.spans, s.ppr)
	switch {
	case !has:
		s.skip(name, "the plan has no ramp_down segments")
	case !dropM && !dropR:
		s.skip(name, "the fan does not stop on the ramp_down")
	default:
		t := s.tol.Duty
		s.add(name, "duty", dutyValue(dm, dr), t.Floor, t.K, 0, false)
	}
}

// rmsOf is the root mean square of m - r over the windows where both rates exist, and how many there were.
func rmsOf(m, r []float64) (float64, int) {
	var sum float64
	var n int
	for i := range m {
		if math.IsNaN(m[i]) || math.IsNaN(r[i]) {
			continue
		}
		d := m[i] - r[i]
		sum += d * d
		n++
	}
	if n == 0 {
		return 0, 0
	}
	return math.Sqrt(sum / float64(n)), n
}

// dutyRMS is D-14's start or stop duty as the 1 s windowed rpm rms of m - r over every span of role.
func (s *scorer) dutyRMS(role, name string) {
	var wins []estimate.Window
	for _, sp := range s.spans {
		if sp.Role == role {
			wins = append(wins, estimate.Grid(sp.From, sp.To, windowLen, windowStride)...)
		}
	}
	if len(wins) == 0 {
		s.skip(name, "the plan has no "+role+" segments")
		return
	}
	v, n := rmsOf(estimate.Series(s.m, wins, s.ppr), estimate.Series(s.r, wins, s.ppr))
	if n == 0 {
		s.skip(name, "no "+role+" window lies inside the recorded counts")
		return
	}
	t := s.tol.DutyRMS
	s.add(name, "rpm", v, t.FloorRPM, t.K, s.rep.RMS, false)
}

// rmsWindowed is the rms of m - r over 1 s windows of the whole trace, leaving out the windows that end within
// settleS after a command.
func (s *scorer) rmsWindowed() {
	const name = "rms_windowed"
	first, last := s.m.T[0], s.m.T[len(s.m.T)-1]
	wins := excludeAfterSteps(estimate.Grid(first, last, windowLen, windowStride), s.cmds)
	v, n := rmsOf(estimate.Series(s.m, wins, s.ppr), estimate.Series(s.r, wins, s.ppr))
	if n == 0 {
		s.skip(name, "the recording has no window long enough to compare")
		return
	}
	t := s.tol.RMS
	s.add(name, "rpm", v, t.FloorRPM, t.K, s.rep.RMS, false)
}
