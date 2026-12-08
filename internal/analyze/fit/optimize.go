package fit

import (
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
	"github.com/zeroflow/esphome-sil/internal/replay"
)

// NelderMead minimises f from x0 with the standard simplex method (reflection 1, expansion 2, contraction
// 0.5, shrink 0.5). The first simplex is x0 and x0 plus scale along each axis. It stops when the spread of f
// over the simplex is below tol*|f_best| + 1e-12, or when f has been called maxEval times: it never calls f
// more often than that. It returns the best point, its value and the number of calls. It is deterministic.
func NelderMead(f func([]float64) float64, x0 []float64, scale float64, maxEval int, tol float64) (x []float64, fx float64, evals int) {
	n := len(x0)
	type vertex struct {
		x []float64
		f float64
	}
	call := func(p []float64) (float64, bool) {
		if evals >= maxEval {
			return 0, false
		}
		evals++
		return f(p), true
	}
	best := func(s []vertex) ([]float64, float64) { return append([]float64(nil), s[0].x...), s[0].f }

	s := make([]vertex, 0, n+1)
	for i := 0; i <= n; i++ {
		p := append([]float64(nil), x0...)
		if i > 0 {
			p[i-1] += scale
		}
		v, ok := call(p)
		if !ok {
			break
		}
		s = append(s, vertex{p, v})
	}
	if len(s) < n+1 { // the budget ended inside the first simplex
		sort.SliceStable(s, func(i, j int) bool { return s[i].f < s[j].f })
		if len(s) == 0 {
			return append([]float64(nil), x0...), math.Inf(1), evals
		}
		x, fx = best(s)
		return x, fx, evals
	}
	along := func(from, to []float64, t float64) []float64 { // from + t*(to-from)
		p := make([]float64, n)
		for i := range p {
			p[i] = from[i] + t*(to[i]-from[i])
		}
		return p
	}
	for {
		sort.SliceStable(s, func(i, j int) bool { return s[i].f < s[j].f })
		if s[n].f-s[0].f <= tol*math.Abs(s[0].f)+1e-12 {
			break
		}
		c := make([]float64, n)
		for _, v := range s[:n] {
			for i := range c {
				c[i] += v.x[i] / float64(n)
			}
		}
		worst := s[n]
		xr := along(worst.x, c, 2) // c + (c - worst)
		fr, ok := call(xr)
		if !ok {
			break
		}
		switch {
		case fr < s[0].f:
			xe := along(worst.x, c, 3) // c + 2(c - worst)
			fe, ok := call(xe)
			if !ok {
				s[n] = vertex{xr, fr}
				sort.SliceStable(s, func(i, j int) bool { return s[i].f < s[j].f })
				x, fx = best(s)
				return x, fx, evals
			}
			if fe < fr {
				s[n] = vertex{xe, fe}
			} else {
				s[n] = vertex{xr, fr}
			}
			continue
		case fr < s[n-1].f:
			s[n] = vertex{xr, fr}
			continue
		}
		var xc []float64
		var fc float64
		outside := fr < worst.f
		if outside {
			xc = along(c, xr, 0.5)
		} else {
			xc = along(c, worst.x, 0.5)
		}
		if fc, ok = call(xc); !ok {
			break
		}
		if (outside && fc <= fr) || (!outside && fc < worst.f) {
			s[n] = vertex{xc, fc}
			continue
		}
		for i := 1; i <= n; i++ { // shrink towards the best vertex
			p := along(s[0].x, s[i].x, 0.5)
			v, ok := call(p)
			if !ok {
				sort.SliceStable(s, func(i, j int) bool { return s[i].f < s[j].f })
				x, fx = best(s)
				return x, fx, evals
			}
			s[i] = vertex{p, v}
		}
	}
	sort.SliceStable(s, func(i, j int) bool { return s[i].f < s[j].f })
	x, fx = best(s)
	return x, fx, evals
}

// problem is the data of one fit: the recording's measured counts and command script, and the objective
// every stage minimises, the sum over 0.5 s windows of the squared difference between the measured and the
// replayed pulse-count increment.
type problem struct {
	measured estimate.Counts
	spans    []recording.Span
	upPts    []point // the sweeps' points, before the ramp tails of shape
	downPts  []point
	script   replay.Script
	entry    replay.Entry // the replay's entry: measure.ReplayEntry of the recording, zero for a from-rest recording
	origin   int64
	port     int
	ppr      int
	tick     time.Duration
	tau2     bool // Options.Tau2: tau2 is the fifth dynamics coordinate and has an identifiability entry
	lagExp   bool // Options.LagSpeed: lag_speed_exp is the next dynamics coordinate (linear) and has an entry
	evals    atomic.Int64
	mu       sync.Mutex // guards windows
	windows  map[[2]int64]*windowSet
}

// windowSet is the 0.5 s windows of one range and the measured increment in each (NaN where the measured
// counts do not cover the window).
type windowSet struct {
	wins []estimate.Window
	dN   []float64
}

// The objective's window: increments over 0.5 s, not over the sample period. A count increment over 0.1 s
// is dominated by pulse quantisation (RESEARCH, anti-patterns).
const objWindow = 500 * time.Millisecond

func newProblem(rec *recording.Recording, tick time.Duration, ppr int) *problem {
	if tick <= 0 {
		tick = model.Tick
	}
	pr := &problem{
		measured: estimate.FromSamples(rec.Samples), spans: rec.Spans(), script: rec.Script(), origin: rec.Origin(),
		port: rec.Header.Port, ppr: ppr, tick: tick, windows: map[[2]int64]*windowSet{},
	}
	pr.entry = measure.ReplayEntry(pr.measured, pr.spans, ppr)
	return pr
}

// full is the range of the whole recording: the first to the last sample.
func (pr *problem) full() (from, to int64) {
	return pr.measured.T[0], pr.measured.T[len(pr.measured.T)-1]
}

func (pr *problem) windowsOf(from, to int64) *windowSet {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	key := [2]int64{from, to}
	if ws, ok := pr.windows[key]; ok {
		return ws
	}
	ws := &windowSet{wins: estimate.Grid(from, to, objWindow, objWindow)}
	ws.dN = make([]float64, len(ws.wins))
	for i, w := range ws.wins {
		a, ok0 := pr.measured.At(w.From)
		b, ok1 := pr.measured.At(w.To)
		if ok0 && ok1 {
			ws.dN[i] = b - a
		} else {
			ws.dN[i] = math.NaN()
		}
	}
	pr.windows[key] = ws
	return ws
}

// replayed is the noise-free counts of p over the whole recording, resampled at the recording's sample times.
func (pr *problem) replayed(p model.Params) estimate.Counts {
	_, to := pr.full()
	return pr.replayedTo(p, to)
}

// replayedTo replays p (a clone with the fit's ppr and no noise) from the first command to device time to. A
// recording entered running is replayed from the hold at EntryDuty (measure.ReplayEntry), the same entry verify
// and report use; a recording from rest is replayed from rest.
func (pr *problem) replayedTo(p model.Params, to int64) estimate.Counts {
	p.Tach = model.TachParams{PPR: pr.ppr}
	tr := replay.Run(p, pr.script, replay.Options{
		Port: pr.port, Tick: pr.tick, End: time.Duration(to-pr.origin) * time.Microsecond, CountsOnly: true,
		Entry: pr.entry,
	})
	return estimate.FromPulses(tr.Pulses, tr.Tick, pr.origin).Resample(pr.measured.T)
}

// sse is the objective of candidate p over [from, to] (device time): p is replayed noise-free (a clone
// with the fit's ppr and no noise, never the recording's seed) from the first command to `to`, at the
// problem's replay tick. That tick is the integration step of the replay and not a sample period: the
// replayed cumulative counts are resampled at the recording's own sample times (D-05) and both series are
// read at the same 0.5 s windows, so a recording of any sample period goes through the same code. A recording
// entered running starts that replay from the hold at EntryDuty (replayedTo).
func (pr *problem) sse(p model.Params, from, to int64) float64 {
	pr.evals.Add(1)
	replayed := pr.replayedTo(p, to)
	ws := pr.windowsOf(from, to)
	var sum float64
	for i, w := range ws.wins {
		if math.IsNaN(ws.dN[i]) {
			continue
		}
		a, ok0 := replayed.At(w.From)
		b, ok1 := replayed.At(w.To)
		if !ok0 || !ok1 {
			continue
		}
		d := ws.dN[i] - (b - a)
		sum += d * d
	}
	return sum
}
