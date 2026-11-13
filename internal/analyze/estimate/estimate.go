// Package estimate is the one rate estimator of the analysis chain: fit, verify and report turn
// cumulative pulse counts into rpm only through Rate, on measured and on replayed counts alike, so a
// difference between the two is never a difference between two estimators.
//
// Tail is the only dwell-tail rule: the window a steady value is read over at the end of a dwell. Fit's
// sweep and ramp-step points, verify's steady and stop-duty tails and the report's sweep points all take
// their window from it, so no caller reads counts from the span before its own.
package estimate

import (
	"math"
	"sort"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// Counts is a cumulative pulse count over device time: T in microseconds, strictly increasing, N the
// count at each T.
type Counts struct {
	T []int64
	N []float64
}

// FromSamples takes the times and cumulative counts of a recording's sample lines.
func FromSamples(s []recording.Sample) Counts {
	c := Counts{T: make([]int64, len(s)), N: make([]float64, len(s))}
	for i, x := range s {
		c.T[i], c.N[i] = x.T, float64(x.N)
	}
	return c
}

// FromPulses maps pulses[k] (a count at k*tick of replay time) to device time origin + k*tick.
func FromPulses(pulses []int64, tick time.Duration, origin int64) Counts {
	step := tick.Microseconds()
	c := Counts{T: make([]int64, len(pulses)), N: make([]float64, len(pulses))}
	for k, n := range pulses {
		c.T[k], c.N[k] = origin+int64(k)*step, float64(n)
	}
	return c
}

// At is the count at device time t, interpolated linearly between the two neighbouring points; it reports
// false outside [T[0], T[last]].
func (c Counts) At(t int64) (float64, bool) {
	n := len(c.T)
	if n == 0 || t < c.T[0] || t > c.T[n-1] {
		return 0, false
	}
	i := sort.Search(n, func(i int) bool { return c.T[i] >= t })
	if c.T[i] == t {
		return c.N[i], true
	}
	f := float64(t-c.T[i-1]) / float64(c.T[i]-c.T[i-1])
	return c.N[i-1] + f*(c.N[i]-c.N[i-1]), true
}

// Resample evaluates c at the given times and keeps those inside its range, so a replayed series sampled at
// a recording's own sample times follows the same path as the measured one.
func (c Counts) Resample(t []int64) Counts {
	out := Counts{T: make([]int64, 0, len(t)), N: make([]float64, 0, len(t))}
	for _, x := range t {
		if v, ok := c.At(x); ok {
			out.T, out.N = append(out.T, x), append(out.N, v)
		}
	}
	return out
}

// Rate is the mean rpm over [t0, t1]: (At(t1)-At(t0)) * 60 / (ppr * (t1-t0)/1e6). It is false when either
// end is outside the counts, t1 <= t0 or ppr < 1.
func Rate(c Counts, t0, t1 int64, ppr int) (float64, bool) {
	if t1 <= t0 || ppr < 1 {
		return 0, false
	}
	n0, ok0 := c.At(t0)
	n1, ok1 := c.At(t1)
	if !ok0 || !ok1 {
		return 0, false
	}
	return (n1 - n0) * 60 / (float64(ppr) * float64(t1-t0) / 1e6), true
}

// Window is a span of device time in microseconds.
type Window struct{ From, To int64 }

// Settle is how much of the start of a dwell is never read as steady: the transition after a command.
const Settle = time.Second

// Tail is the window a steady value is read over at the end of the dwell [from, to] (microseconds): its
// last nominal, but never more than the dwell minus Settle, so the window lies inside the dwell and a short
// dwell never reads counts from the span before it. L = min(nominal, (to-from) - Settle), the window is
// [to-L, to], and there is none (false) when L <= 0, that is for a dwell of Settle or less.
func Tail(from, to int64, nominal time.Duration) (Window, bool) {
	l := min(nominal.Microseconds(), (to-from)-Settle.Microseconds())
	if l <= 0 {
		return Window{}, false
	}
	return Window{From: to - l, To: to}, true
}

// Grid returns the windows [from+i*stride, from+i*stride+length] that end at or before to. The first
// window starts at from (offset 0).
func Grid(from, to int64, length, stride time.Duration) []Window {
	l, s := length.Microseconds(), stride.Microseconds()
	if l <= 0 || s <= 0 {
		return nil
	}
	var w []Window
	for f := from; f+l <= to; f += s {
		w = append(w, Window{From: f, To: f + l})
	}
	return w
}

// Series applies Rate to each window: NaN where the rate is not available.
func Series(c Counts, w []Window, ppr int) []float64 {
	out := make([]float64, len(w))
	for i, x := range w {
		if v, ok := Rate(c, x.From, x.To, ppr); ok {
			out[i] = v
		} else {
			out[i] = math.NaN()
		}
	}
	return out
}
