// Package compare judges a fan file against a recording: it replays the recording's command timeline
// through the plant of the fan file (noise-free, the one model.Plant code path), puts the measured and the
// replayed cumulative counts through the same estimator over the same device-time windows, scores each
// metric against its own tolerance and returns a verdict that names the tolerance it was judged against.
//
// The verdict is a list of per-test metrics (metrics.go): every sweep dwell, every step of at least 500 rpm,
// the start from rest, the start and stop duty of the ramps and the windowed rms of the whole trace. Each has
// its own limit max(floor, k x repeatability), where the repeatability is the pass-to-pass noise of the
// recording's own repeat block (repeat.go). A metric that cannot be computed is listed in Skipped with its
// reason, never emitted as NaN and never left out silently.
package compare

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
	"github.com/zeroflow/esphome-sil/internal/replay"
)

// RMSTol is the tolerance of the rms_windowed metric: the limit is max(FloorRPM, K x repeatability).
type RMSTol struct{ FloorRPM, K float64 }

// SteadyTol is the tolerance of the steady_<direction>_<duty> metrics (the 5 s tail rate of every sweep
// dwell). A point within ThresholdMargin of the verified fan's own start duty (sweep up) or stop duty (sweep
// down) is threshold-adjacent (D-31) and gets the relaxed floor max(NearFloorRPM, NearFloorRel x replay rpm)
// and NearK; every other point gets max(FloorRPM, FloorRel x replay rpm) and K.
type SteadyTol struct {
	FloorRPM, FloorRel, K, ThresholdMargin, NearFloorRPM, NearFloorRel, NearK float64
}

// BiasTol is the tolerance of steady_bias_up and steady_bias_down: the mean signed relative error per
// direction, over the points that are not threshold-adjacent. The limit is max(FloorRel, K x repeatability).
type BiasTol struct{ FloorRel, K float64 }

// T90Tol is the tolerance of the t90_step metrics: the limit is max(FloorS, FloorRel x replay t90,
// K x repeatability). A step smaller than MinStepRPM in the replay is not scored.
type T90Tol struct{ FloorS, FloorRel, K, MinStepRPM float64 }

// LatencyTol is the tolerance of start_latency: its limit is FloorS alone. The repeat block of the built-in
// plans holds no start from rest, so the latency has no measured repeatability to multiply, and the noise of
// another quantity (the t90 class) must not stand in for it. K is kept so the file schema stays 1, but
// LoadTolerance refuses a K other than 0 and Verify scores the metric with repeatability 0 whatever K holds.
// Measuring a latency repeatability needs a repeated start from rest in the plan, a later plan change.
type LatencyTol struct{ FloorS, K float64 }

// DutyTol is the tolerance of start_duty and stop_duty (D-28): the detected thresholds compared directly.
// Floor is two ramp steps; the repeat block holds no thresholds, so there is no repeatability.
type DutyTol struct{ Floor, K float64 }

// DutyRMSTol is the tolerance of start_duty_rms and stop_duty_rms: max(FloorRPM, K x repeatability).
type DutyRMSTol struct{ FloorRPM, K float64 }

// Tolerance says how strict a verdict is and where that came from. Provisional marks a tolerance that has
// not been calibrated against real recordings; the verdict repeats it. Source is "builtin" or the path of
// a tolerance file, whose sha256 is SHA256.
type Tolerance struct {
	Source, SHA256 string
	Provisional    bool
	Steady         SteadyTol
	SteadyBias     BiasTol
	T90            T90Tol
	StartLatency   LatencyTol
	Duty           DutyTol
	DutyRMS        DutyRMSTol
	RMS            RMSTol
}

// DefaultTolerance is the built-in tolerance (D-15): provisional until calibrated against real recordings.
// Its floors and k are tuned by TestToleranceCalibration on the tuning seeds 1..20 only (D-30); the method
// constants of metrics.go, ThresholdMargin and the duty floor 0.02 (two ramp steps, D-28) are never tuned.
var DefaultTolerance = Tolerance{
	Source: "builtin", Provisional: true,
	Steady: SteadyTol{
		FloorRPM: 60, FloorRel: 0.03, K: 3, ThresholdMargin: 0.03,
		NearFloorRPM: 70, NearFloorRel: 0.10, NearK: 3,
	},
	SteadyBias:   BiasTol{FloorRel: 0.03, K: 0},
	T90:          T90Tol{FloorS: 2.5, FloorRel: 0.35, K: 3, MinStepRPM: 500},
	StartLatency: LatencyTol{FloorS: 0.5, K: 0},
	Duty:         DutyTol{Floor: 0.02, K: 0},
	DutyRMS:      DutyRMSTol{FloorRPM: 40, K: 0},
	RMS:          RMSTol{FloorRPM: 32, K: 1.5},
}

// Metric is one scored comparison. Limit is max(Floor, K x Repeatability); Pass is Value <= Limit, decided on
// the float64 values with no further rounding. NearThreshold marks a sweep point scored with the relaxed
// limit of D-31.
type Metric struct {
	Name          string  `json:"name"`
	Value         float64 `json:"value"`
	Limit         float64 `json:"limit"`
	Floor         float64 `json:"floor"`
	K             float64 `json:"k"`
	Repeatability float64 `json:"repeatability"`
	Unit          string  `json:"unit"`
	Pass          bool    `json:"pass"`
	NearThreshold bool    `json:"near_threshold,omitempty"`
}

// Skip names a metric that could not be computed and why.
type Skip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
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

// Verdict is the answer of verify. Code is "tolerance_exceeded" when Pass is false. Holdout is false when
// the recording is the one the fan was fitted from: such a verdict is an in-sample check.
type Verdict struct {
	Pass            bool          `json:"pass"`
	Code            string        `json:"code,omitempty"`
	Plan            string        `json:"plan"`
	Holdout         bool          `json:"holdout"`
	Metrics         []Metric      `json:"metrics"`
	Skipped         []Skip        `json:"skipped"`
	Repeatability   RepeatInfo    `json:"repeatability"`
	Tolerance       ToleranceInfo `json:"tolerance"`
	RecordingSHA256 string        `json:"recording_sha256"`
	FanSHA256       string        `json:"fan_sha256"`
	Window          WindowInfo    `json:"window"`
}

// ErrNoTach is returned by Verify for a fan file without a [tach] table: there is nothing to count pulses
// with. The fan file is at fault, and the user can fix it.
var ErrNoTach = errors.New("verify needs a fan with a [tach] table")

// ErrNothingToScore is returned by Verify for a recording in which no segment can be scored (for example a
// plan of one short rest segment). The recording is at fault, not the fan: it is machine-written, so the
// user cannot fix it by editing a file.
var ErrNothingToScore = errors.New("the recording has no segment verify can score")

// Score is limit = max(floor, k*rep) and pass = value <= limit.
func Score(value, floor, k, rep float64) (limit float64, pass bool) {
	limit = math.Max(floor, k*rep)
	return limit, value <= limit
}

// Verify judges fan against rec under tol. The fan is replayed noise-free: a real recording has no known
// noise seed, and the tolerance carries the measured noise through the repeatability. A recording entered
// running is replayed from the hold at EntryDuty (measure.ReplayEntry), the same entry the fit and the report
// use; a recording from rest is replayed from rest.
func Verify(rec *recording.Recording, fan model.Params, fanSHA256 string, tol Tolerance) (Verdict, error) {
	if fan.Tach.PPR == 0 {
		return Verdict{}, ErrNoTach
	}
	ppr := fan.Tach.PPR
	clone := fan.Clone()
	clone.Tach.NoiseRPM = 0

	measured := estimate.FromSamples(rec.Samples)
	trace := replay.Run(clone, rec.Script(), replay.Options{
		Port: rec.Header.Port, Tick: model.Tick, End: rec.End(), CountsOnly: true,
		Entry: measure.ReplayEntry(measured, rec.Spans(), ppr),
	})
	replayed := estimate.FromPulses(trace.Pulses, trace.Tick, rec.Origin()).Resample(measured.T)

	spans := rec.Spans()
	rep := repeatInfo(spans, measured, ppr, tol)
	sc := &scorer{tol: tol, rep: rep, m: measured, r: replayed, ppr: ppr, fan: fan, spans: spans, cmds: rec.Cmds}
	sc.run()
	if len(sc.metrics) == 0 {
		return Verdict{}, ErrNothingToScore
	}

	if sc.skipped == nil {
		sc.skipped = []Skip{} // a JSON array, never null
	}
	v := Verdict{
		Pass: true, Plan: rec.Header.Plan.Name,
		Holdout: fan.Measured == nil || fan.Measured.RecordingSHA256 != rec.SHA256,
		Metrics: sc.metrics, Skipped: sc.skipped, Repeatability: rep,
		Tolerance:       ToleranceInfo{Source: tol.Source, Provisional: tol.Provisional},
		RecordingSHA256: rec.SHA256, FanSHA256: fanSHA256,
		Window: WindowInfo{LenS: windowLen.Seconds(), StrideS: windowStride.Seconds()},
	}
	if tol.SHA256 != "" {
		s := tol.SHA256
		v.Tolerance.SHA256 = &s
	}
	for _, x := range sc.metrics {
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
	one := time.Duration(settleS * float64(time.Second)).Microseconds()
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

// String names a metric result for the one-line summary.
func (m Metric) String() string {
	return fmt.Sprintf("%s %.4g %s (limit %.4g)", m.Name, m.Value, m.Unit, m.Limit)
}
