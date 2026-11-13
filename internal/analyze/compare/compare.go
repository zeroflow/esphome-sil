// Package compare judges a fan file against a recording: it replays the recording's command timeline
// through the plant of the fan file (noise-free, the one model.Plant code path), puts the measured and the
// replayed cumulative counts through the same estimator over the same device-time windows, scores each
// metric against its tolerance and returns a verdict that names the tolerance it was judged against.
package compare

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
	"github.com/zeroflow/esphome-sil/internal/replay"
)

// The window the metrics are computed over: 1 s long, advancing 0.5 s, starting at the first sample (D-14).
const (
	windowLen    = time.Second
	windowStride = 500 * time.Millisecond
)

// RMSTol is the tolerance of the rms_windowed metric: the limit is max(FloorRPM, K x repeatability).
type RMSTol struct{ FloorRPM, K float64 }

// Tolerance says how strict a verdict is and where that came from. Provisional marks a tolerance that has
// not been calibrated against real recordings; the verdict repeats it.
type Tolerance struct {
	Source, SHA256 string
	Provisional    bool
	RMS            RMSTol
}

// DefaultTolerance is the built-in tolerance (D-15): provisional until calibrated.
var DefaultTolerance = Tolerance{Source: "builtin", Provisional: true, RMS: RMSTol{FloorRPM: 40, K: 2}}

// Metric is one scored comparison. Limit is max(Floor, K x Repeatability); Pass is Value <= Limit.
type Metric struct {
	Name          string  `json:"name"`
	Value         float64 `json:"value"`
	Limit         float64 `json:"limit"`
	Floor         float64 `json:"floor"`
	K             float64 `json:"k"`
	Repeatability float64 `json:"repeatability"`
	Unit          string  `json:"unit"`
	Pass          bool    `json:"pass"`
}

// ToleranceInfo is the tolerance as the verdict names it: SHA256 is null for the built-in one.
type ToleranceInfo struct {
	Source      string  `json:"source"`
	SHA256      *string `json:"sha256"`
	Provisional bool    `json:"provisional"`
}

// WindowInfo is the estimator window of the verdict, in seconds.
type WindowInfo struct {
	LenS    float64 `json:"len_s"`
	StrideS float64 `json:"stride_s"`
	OffsetS float64 `json:"offset_s"`
}

// Verdict is the answer of verify. Code is "tolerance_exceeded" when Pass is false.
type Verdict struct {
	Pass            bool          `json:"pass"`
	Code            string        `json:"code,omitempty"`
	Metrics         []Metric      `json:"metrics"`
	Tolerance       ToleranceInfo `json:"tolerance"`
	RecordingSHA256 string        `json:"recording_sha256"`
	FanSHA256       string        `json:"fan_sha256"`
	Window          WindowInfo    `json:"window"`
}

// Score is limit = max(floor, k*rep) and pass = value <= limit.
func Score(value, floor, k, rep float64) (limit float64, pass bool) {
	limit = math.Max(floor, k*rep)
	return limit, value <= limit
}

// Verify judges fan against rec under tol. The fan is replayed noise-free: a real recording has no known
// noise seed, and the tolerance carries the measured noise through the repeatability.
func Verify(rec *recording.Recording, fan model.Params, fanSHA256 string, tol Tolerance) (Verdict, error) {
	if fan.Tach.PPR == 0 {
		return Verdict{}, errors.New("verify needs a fan with a [tach] table")
	}
	ppr := fan.Tach.PPR
	clone := fan.Clone()
	clone.Tach.NoiseRPM = 0

	trace := replay.Run(clone, rec.Script(), replay.Options{
		Port: rec.Header.Port, Tick: model.Tick, End: rec.End(), CountsOnly: true,
	})
	measured := estimate.FromSamples(rec.Samples)
	replayed := estimate.FromPulses(trace.Pulses, trace.Tick, rec.Origin()).Resample(measured.T)

	first, last := measured.T[0], measured.T[len(measured.T)-1]
	wins := excludeAfterSteps(estimate.Grid(first, last, windowLen, windowStride), rec.Cmds)
	m := estimate.Series(measured, wins, ppr)
	r := estimate.Series(replayed, wins, ppr)
	var sum float64
	var n int
	for i := range wins {
		if math.IsNaN(m[i]) || math.IsNaN(r[i]) {
			continue
		}
		d := m[i] - r[i]
		sum += d * d
		n++
	}
	if n == 0 {
		return Verdict{}, errors.New("the recording has no window long enough to compare")
	}
	value := math.Sqrt(sum / float64(n))

	rep := repeatability(rec, measured, ppr)
	limit, pass := Score(value, tol.RMS.FloorRPM, tol.RMS.K, rep)
	metrics := []Metric{{
		Name: "rms_windowed", Value: value, Limit: limit, Floor: tol.RMS.FloorRPM, K: tol.RMS.K,
		Repeatability: rep, Unit: "rpm", Pass: pass,
	}}
	v := Verdict{
		Pass: true, Metrics: metrics,
		Tolerance:       ToleranceInfo{Source: tol.Source, Provisional: tol.Provisional},
		RecordingSHA256: rec.SHA256, FanSHA256: fanSHA256,
		Window: WindowInfo{LenS: windowLen.Seconds(), StrideS: windowStride.Seconds()},
	}
	if tol.SHA256 != "" {
		s := tol.SHA256
		v.Tolerance.SHA256 = &s
	}
	for _, x := range metrics {
		v.Pass = v.Pass && x.Pass
	}
	if !v.Pass {
		v.Code = "tolerance_exceeded"
	}
	return v, nil
}

// excludeAfterSteps drops every window that ends within one second after a command other than the first:
// the first window after a step still holds the transition (D-14).
func excludeAfterSteps(w []estimate.Window, cmds []recording.Cmd) []estimate.Window {
	one := windowLen.Microseconds()
	out := w[:0:0]
	for _, x := range w {
		keep := true
		for _, c := range cmds[1:] {
			if x.To > c.T && x.To <= c.T+one {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, x)
		}
	}
	return out
}

// repeatability is the noise of one measured rate from the recording's repeat block (D-13 as amended by
// D-32): the spans of role repeat are grouped by Group, every pair of groups (pass1/pass2, pass1/pass3,
// pass2/pass3) is aligned window by window from each group's first span, and
// r = sqrt(mean((a-b)^2 / 2)) over all aligned pairs of measured rates. It is 0 for fewer than two groups.
func repeatability(rec *recording.Recording, measured estimate.Counts, ppr int) float64 {
	type group struct {
		name     string
		from, to int64
	}
	var groups []group
	idx := map[string]int{}
	for _, s := range rec.Spans() {
		if s.Role != recording.RoleRepeat {
			continue
		}
		i, ok := idx[s.Group]
		if !ok {
			i = len(groups)
			idx[s.Group] = i
			groups = append(groups, group{name: s.Group, from: s.From})
		}
		groups[i].to = s.To
	}
	rates := make([][]float64, len(groups))
	for i, g := range groups {
		rates[i] = estimate.Series(measured, estimate.Grid(g.from, g.to, windowLen, windowStride), ppr)
	}
	var sum float64
	var n int
	for i := 0; i < len(groups); i++ {
		for j := i + 1; j < len(groups); j++ {
			for k := 0; k < len(rates[i]) && k < len(rates[j]); k++ {
				a, b := rates[i][k], rates[j][k]
				if math.IsNaN(a) || math.IsNaN(b) {
					continue
				}
				sum += (a - b) * (a - b) / 2
				n++
			}
		}
	}
	if n == 0 {
		return 0
	}
	return math.Sqrt(sum / float64(n))
}

// String names a metric result for the one-line summary.
func (m Metric) String() string {
	return fmt.Sprintf("%s %.4g %s (limit %.4g)", m.Name, m.Value, m.Unit, m.Limit)
}
