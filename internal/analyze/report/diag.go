package report

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// The diagnosis sections of one recording (p12-pro-model, spec fan-report): the steady curve, the
// superimposed steps, the response times and the worst-replayed segments. Each answers one question about
// how the fitted model differs from the real fan; none of them judges it.

// Superimposed steps: which steps, over how long, read how.
const (
	stepMinDwell = 10 * time.Second        // a step shorter than this is not drawn
	stepSpan     = 25 * time.Second        // the axis: seconds since the command
	stepStride   = 250 * time.Millisecond  // one point per stride; the rate window is centred on it
	stepWin      = 2 * time.Second         // the rate window, as compare reads t90 (one pulse of a 2 PPR fan is 15 rpm)
	stepPre      = 2 * time.Second         // rpm0 is the rate over this window just before the command
	stepEnd      = 4 * time.Second         // rpm_end is the rate over this window at the end of the span
	stepNoiseK   = 3.0                     // a step below stepNoiseK x the tach noise is left out
	worstRows    = 10                      // rows of the worst-segments table
	worstSettle  = 1000 * time.Millisecond // windows ending this soon after the command are left out (rms_windowed)
)

// The start-rpm bands the response-time points are coloured by.
var respBands = []struct {
	lo    float64
	label string
}{{0, "start < 700 rpm"}, {700, "start 700-1200 rpm"}, {1200, "start 1200-1700 rpm"}, {1700, "start >= 1700 rpm"}}

// steadyJSON is the steady-curve plot: x is the union of every point and knot duty, ascending; each series
// has a value where it has one and null elsewhere.
type steadyJSON struct {
	ID        string          `json:"id"`
	X         json.RawMessage `json:"x"`
	Up        json.RawMessage `json:"up"`
	Down      json.RawMessage `json:"down"`
	CurveUp   json.RawMessage `json:"curve_up"`
	CurveDown json.RawMessage `json:"curve_down"`
}

// stepsJSON is the superimposed-step plot: x is seconds since the command, one measured and one model
// trace per drawn step, and the two means.
type stepsJSON struct {
	ID           string            `json:"id"`
	X            json.RawMessage   `json:"x"`
	Measured     []json.RawMessage `json:"measured"`
	Model        []json.RawMessage `json:"model"`
	MeanMeasured json.RawMessage   `json:"mean_measured"`
	MeanModel    json.RawMessage   `json:"mean_model"`
}

// respJSON is the response-time plot data of the drawn steps, ascending by size.
type respJSON struct {
	ID     string          `json:"id"`
	Bands  []string        `json:"bands"`
	Size   json.RawMessage `json:"size"`
	Band   []int           `json:"band"`
	T50    json.RawMessage `json:"t50"`
	T90    json.RawMessage `json:"t90"`
	T50Mod json.RawMessage `json:"t50_model"`
	T90Mod json.RawMessage `json:"t90_model"`
}

// worstRow is one row of the worst-segments table.
type worstRow struct {
	Seg, Role, From, To, RMS string
	Plot                     string  // the id of the whole-recording time plot the link zooms
	T0, T1                   float64 // seconds from the first command
	T0s, T1s                 string
}

// steadyPoint is one end-of-dwell reading.
type steadyPoint struct {
	duty, rpm float64
	up        bool
}

// steadyPoints is the measured end-of-dwell rate of every top, sweep_up and sweep_down span. sweep_up is up
// and sweep_down down; a top dwell is up when its duty is above the previous span's.
func (s side) steadyPoints() []steadyPoint {
	var out []steadyPoint
	prev := math.NaN()
	for _, sp := range s.rec.Spans() {
		duty := prev
		prev = sp.Duty
		var up bool
		switch sp.Role {
		case recording.RoleSweepUp:
			up = true
		case recording.RoleSweepDown:
			up = false
		case recording.RoleTop:
			up = !(sp.Duty < duty) // a first span or a rise is up
		default:
			continue
		}
		w, ok := estimate.Tail(sp.From, sp.To, tailNominal)
		if !ok {
			continue
		}
		m, _ := s.rates(w)
		if math.IsNaN(m) {
			continue
		}
		out = append(out, steadyPoint{duty: sp.Duty, rpm: m, up: up})
	}
	return out
}

// steadyPlot is nil when the recording has no top, sweep_up or sweep_down reading.
func (s side) steadyPlot(fan model.Params) *steadyJSON {
	pts := s.steadyPoints()
	if len(pts) == 0 {
		return nil
	}
	down := fan.Curve.Down
	if len(down) == 0 {
		down = fan.Curve.Up
	}
	var xs []float64
	for _, p := range pts {
		xs = append(xs, p.duty)
	}
	for _, c := range []model.Curve{fan.Curve.Up, down} {
		for _, k := range c {
			xs = append(xs, k.Duty)
		}
	}
	sort.Float64s(xs)
	xs = slices.CompactFunc(xs, func(a, b float64) bool { return math.Abs(a-b) < 5e-4 })
	idx := func(d float64) int {
		i := sort.SearchFloat64s(xs, d-5e-4)
		return min(i, len(xs)-1)
	}
	nan := func() []float64 {
		v := make([]float64, len(xs))
		for i := range v {
			v[i] = math.NaN()
		}
		return v
	}
	up, dn, cu, cd := nan(), nan(), nan(), nan()
	for _, p := range pts {
		if p.up {
			up[idx(p.duty)] = p.rpm
		} else {
			dn[idx(p.duty)] = p.rpm
		}
	}
	for i, x := range xs {
		if len(fan.Curve.Up) > 0 {
			cu[i] = fan.Curve.Up.At(x)
		}
		if len(down) > 0 {
			cd[i] = down.At(x)
		}
	}
	return &steadyJSON{X: jsonNums(xs, decDuty), Up: jsonNums(up, decRPM), Down: jsonNums(dn, decRPM),
		CurveUp: jsonNums(cu, decRPM), CurveDown: jsonNums(cd, decRPM)}
}

// stepTrace is one step of the superimposed set.
type stepTrace struct {
	seg              int
	m0, mEnd         float64
	measured, model  []float64 // normalised, on stepOffsets
	t50, t90         float64   // measured, s since the command
	t50Mod, t90Mod   float64   // model
	leftOut, because string
	fromDuty, toDuty float64
}

// stepOffsets are the x values of the superimposed plot, seconds since the command: from -stepWin/2, whose
// centred window ends at the command and is rpm0's window (so every trace starts at 0), to stepSpan.
func stepOffsets() []float64 {
	first := -stepWin / 2
	n := int((stepSpan-first)/stepStride) + 1
	out := make([]float64, n)
	for k := range out {
		out[k] = (first + time.Duration(k)*stepStride).Seconds()
	}
	return out
}

// noiseFloor is the noise of a 1 s reading the left-out rule uses ("the recording's tach noise"): the fan
// file's tach noise_rpm, fitted from the recording, together with the count quantisation of a 1 s window
// (one pulse is 60/ppr rpm, variance q^2/6 for a difference of two rounded counts).
func (s side) noiseFloor(noiseRPM float64) float64 {
	q := 60 / float64(s.ppr)
	return math.Sqrt(noiseRPM*noiseRPM + q*q/6)
}

// stepTraces reads every step span of at least stepMinDwell: rpm0 just before the command, rpm_end at the end
// of the first stepSpan of the dwell, and the response normalised to them, each side by its own rpm0 and
// rpm_end. A step whose measured change is under stepNoiseK x the noise floor, or that has no rpm0 or rpm_end,
// is left out with the reason.
func (s side) stepTraces(noiseRPM float64) []stepTrace {
	offs := stepOffsets()
	limit := stepNoiseK * s.noiseFloor(noiseRPM)
	var out []stepTrace
	spans := s.rec.Spans()
	for i, sp := range spans {
		if sp.Role != recording.RoleStep || time.Duration(sp.To-sp.From)*time.Microsecond < stepMinDwell {
			continue
		}
		tr := stepTrace{seg: sp.Seg, toDuty: sp.Duty, fromDuty: math.NaN(),
			t50: math.NaN(), t90: math.NaN(), t50Mod: math.NaN(), t90Mod: math.NaN()}
		if i > 0 {
			tr.fromDuty = spans[i-1].Duty
		}
		end := min(sp.To, sp.From+stepSpan.Microseconds())
		m0, r0 := s.rates(estimate.Window{From: sp.From - stepPre.Microseconds(), To: sp.From})
		mEnd, rEnd := s.rates(estimate.Window{From: end - stepEnd.Microseconds(), To: end})
		tr.m0, tr.mEnd = m0, mEnd
		switch {
		case i == 0 || math.IsNaN(m0) || math.IsNaN(mEnd):
			tr.leftOut, tr.because = "yes", "no rate before the command or at the end of the step"
		case math.Abs(mEnd-m0) < limit:
			tr.leftOut, tr.because = "yes", fmt.Sprintf("change %s rpm is under %g x the tach noise (%s rpm)",
				fixed(math.Abs(mEnd-m0), decRPM), stepNoiseK, fixed(limit, decRPM))
		}
		if tr.leftOut != "" {
			out = append(out, tr)
			continue
		}
		half := (stepWin / 2).Microseconds()
		tr.measured, tr.model = make([]float64, len(offs)), make([]float64, len(offs))
		for k, o := range offs {
			c := sp.From + int64(o*1e6)
			tr.measured[k], tr.model[k] = math.NaN(), math.NaN()
			if c+half > end {
				continue
			}
			m, r := s.rates(estimate.Window{From: c - half, To: c + half})
			tr.measured[k] = (m - m0) / (mEnd - m0)
			if math.Abs(rEnd-r0) >= limit/stepNoiseK { // the model moves at all
				tr.model[k] = (r - r0) / (rEnd - r0)
			}
		}
		tr.t50, tr.t90 = crossing(offs, tr.measured, 0.5), crossing(offs, tr.measured, 0.9)
		tr.t50Mod, tr.t90Mod = crossing(offs, tr.model, 0.5), crossing(offs, tr.model, 0.9)
		out = append(out, tr)
	}
	return out
}

// crossing is the first time a normalised response reaches level, linearly interpolated between the two
// points around it; NaN when it never does.
func crossing(xs, ys []float64, level float64) float64 {
	for k := 1; k < len(ys); k++ {
		a, b := ys[k-1], ys[k]
		if math.IsNaN(a) || math.IsNaN(b) {
			continue
		}
		if a < level && b >= level {
			return xs[k-1] + (level-a)/(b-a)*(xs[k]-xs[k-1])
		}
	}
	return math.NaN()
}

// stepsPlot builds the superimposed-step plot and the response-time data from the drawn traces; both nil when
// none is drawn.
func stepsPlot(traces []stepTrace) (*stepsJSON, *respJSON) {
	var drawn []stepTrace
	for _, t := range traces {
		if t.leftOut == "" {
			drawn = append(drawn, t)
		}
	}
	if len(drawn) == 0 {
		return nil, nil
	}
	offs := stepOffsets()
	mean := func(pick func(stepTrace) []float64) []float64 {
		out := make([]float64, len(offs))
		for k := range offs {
			sum, n := 0.0, 0
			for _, t := range drawn {
				if v := pick(t)[k]; !math.IsNaN(v) {
					sum, n = sum+v, n+1
				}
			}
			out[k] = math.NaN()
			if n > 0 {
				out[k] = sum / float64(n)
			}
		}
		return out
	}
	st := &stepsJSON{X: jsonNums(offs, decSec),
		MeanMeasured: jsonNums(mean(func(t stepTrace) []float64 { return t.measured }), decDuty),
		MeanModel:    jsonNums(mean(func(t stepTrace) []float64 { return t.model }), decDuty)}
	for _, t := range drawn {
		st.Measured = append(st.Measured, jsonNums(t.measured, decDuty))
		st.Model = append(st.Model, jsonNums(t.model, decDuty))
	}

	byS := slices.Clone(drawn)
	sort.SliceStable(byS, func(i, j int) bool { return math.Abs(byS[i].mEnd-byS[i].m0) < math.Abs(byS[j].mEnd-byS[j].m0) })
	n := len(byS)
	size, t50, t90, t50m, t90m := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	rp := &respJSON{Band: make([]int, n)}
	for _, b := range respBands {
		rp.Bands = append(rp.Bands, b.label)
	}
	for i, t := range byS {
		size[i], t50[i], t90[i], t50m[i], t90m[i] = math.Abs(t.mEnd-t.m0), t.t50, t.t90, t.t50Mod, t.t90Mod
		rp.Band[i] = bandOf(t.m0)
	}
	rp.Size, rp.T50, rp.T90, rp.T50Mod, rp.T90Mod = jsonNums(size, decRPM), jsonNums(t50, decSec), jsonNums(t90, decSec),
		jsonNums(t50m, decSec), jsonNums(t90m, decSec)
	return st, rp
}

// bandOf is the index of the start-rpm band of rpm0.
func bandOf(rpm0 float64) int {
	b := 0
	for i, r := range respBands {
		if rpm0 >= r.lo {
			b = i
		}
	}
	return b
}

// worstSegments ranks every span by the rms of measured minus replayed 1 s rates (every 0.5 s, leaving out
// the windows that end within worstSettle of the command, as rms_windowed does) and keeps the worstRows
// highest. A span without a window is not ranked.
func (s side) worstSegments(plotID string) []worstRow {
	type ranked struct {
		i   int
		rms float64
	}
	spans := s.rec.Spans()
	origin := s.rec.Origin()
	var rs []ranked
	for i, sp := range spans {
		var sum float64
		n := 0
		for _, w := range estimate.Grid(sp.From, sp.To, winLen, winStride) {
			if w.To <= sp.From+worstSettle.Microseconds() {
				continue
			}
			m, r := s.rates(w)
			if math.IsNaN(m) || math.IsNaN(r) {
				continue
			}
			sum += (m - r) * (m - r)
			n++
		}
		if n > 0 {
			rs = append(rs, ranked{i, math.Sqrt(sum / float64(n))})
		}
	}
	sort.SliceStable(rs, func(a, b int) bool { return rs[a].rms > rs[b].rms })
	if len(rs) > worstRows {
		rs = rs[:worstRows]
	}
	out := make([]worstRow, 0, len(rs))
	for _, r := range rs {
		sp := spans[r.i]
		from := "start"
		if r.i > 0 {
			from = compact(spans[r.i-1].Duty)
		}
		t0, t1 := float64(sp.From-origin)/1e6, float64(sp.To-origin)/1e6
		out = append(out, worstRow{Seg: fmt.Sprint(sp.Seg + 1), Role: noLinkText(sp.Role), From: from, To: compact(sp.Duty),
			RMS: fixed(r.rms, decRPM), Plot: plotID, T0: t0, T1: t1, T0s: fixed(t0, 1), T1s: fixed(t1, 1)})
	}
	return out
}
