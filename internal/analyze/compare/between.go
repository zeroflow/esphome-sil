package compare

import (
	"fmt"
	"math"
	"strconv"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// planDutyTol is how far two recordings of one plan may put the same segment's duty apart: one 11-bit PWM
// step (the Rev 4.0 ledc at 25 kHz), the coarsest quantisation a board applies.
const planDutyTol = 1.0/2047 + 1e-9

// PlanMismatchError is returned by Between for two recordings that are not of the same plan. Segment is the
// 0-based index of the first segment that differs (the shorter plan's length for a different segment count),
// Field is what differs ("count", "role", "group", "duty", "dwell" or "cmd") and Ref and Other are the two
// values.
type PlanMismatchError struct {
	Segment    int
	Field      string
	Ref, Other string
}

func (e *PlanMismatchError) Error() string {
	return fmt.Sprintf("the recordings are not of the same plan: segment %d %s differs (%s vs %s)", e.Segment, e.Field, e.Ref, e.Other)
}

// samePlan checks that other was recorded with the plan of ref: the same number of segments and, per
// segment, the same role and group, a duty within one 11-bit step and a dwell within one sample period of
// ref, and the same segment on every cmd line.
func samePlan(ref, other *recording.Recording) error {
	a, b := ref.Header.Plan.Segments, other.Header.Plan.Segments
	if len(a) != len(b) {
		return &PlanMismatchError{Segment: min(len(a), len(b)), Field: "count", Ref: strconv.Itoa(len(a)), Other: strconv.Itoa(len(b))}
	}
	period := ref.SamplePeriod().Seconds()
	for i := range a {
		x, y := a[i], b[i]
		switch {
		case x.Role != y.Role:
			return &PlanMismatchError{Segment: i, Field: "role", Ref: x.Role, Other: y.Role}
		case x.Group != y.Group:
			return &PlanMismatchError{Segment: i, Field: "group", Ref: x.Group, Other: y.Group}
		case math.Abs(x.Duty-y.Duty) > planDutyTol:
			return &PlanMismatchError{Segment: i, Field: "duty", Ref: fmtDuty(x.Duty), Other: fmtDuty(y.Duty)}
		case math.Abs(x.DwellS-y.DwellS) > period+1e-9:
			return &PlanMismatchError{Segment: i, Field: "dwell", Ref: fmtDuty(x.DwellS) + " s", Other: fmtDuty(y.DwellS) + " s"}
		}
	}
	if len(ref.Cmds) != len(other.Cmds) {
		return &PlanMismatchError{Segment: min(len(ref.Cmds), len(other.Cmds)), Field: "cmd", Ref: strconv.Itoa(len(ref.Cmds)), Other: strconv.Itoa(len(other.Cmds))}
	}
	for i := range ref.Cmds {
		if ref.Cmds[i].Seg != other.Cmds[i].Seg {
			return &PlanMismatchError{Segment: i, Field: "cmd", Ref: strconv.Itoa(ref.Cmds[i].Seg), Other: strconv.Itoa(other.Cmds[i].Seg)}
		}
	}
	return nil
}

// retime is the counts of other laid onto the time axis of ref: for every span the samples inside other's
// span (its last span includes its end) are shifted by the difference of the two span starts, so each segment
// of other starts where the same segment of ref starts. A shifted sample that is not after the previous kept
// one is dropped (a dwell a sample period longer overlaps the next span).
func retime(other *recording.Recording, rs, os []recording.Span) estimate.Counts {
	var c estimate.Counts
	k := 0
	for i, sp := range os {
		dt := rs[i].From - sp.From
		last := i == len(os)-1
		for k < len(other.Samples) && other.Samples[k].T < sp.From {
			k++
		}
		for ; k < len(other.Samples); k++ {
			s := other.Samples[k]
			if s.T > sp.To || (s.T == sp.To && !last) {
				break
			}
			t := s.T + dt
			if n := len(c.T); n > 0 && t <= c.T[n-1] {
				continue
			}
			c.T, c.N = append(c.T, t), append(c.N, float64(s.N))
		}
	}
	return c
}

// Between scores one recording against another of the same plan: the measured counts of ref take the place
// of the measurement and the re-timed measured counts of other the place of the replay, through the same
// scorer and the same estimators as Verify. It is the repeatability pass of the pre-registration rule
// (PD-05): the Value of every metric is how far two runs of the same fan lie apart, in the unit and on the
// windows the verdict of a model is judged in. ref supplies the spans, the commands and the repeat block
// (Repeatability); the fan supplies the tach and the thresholds that classify the sweep points. Plans that do
// not match are refused with a *PlanMismatchError.
//
// The Verdict has Holdout false, Plan the plan's name and RecordingSHA256 that of ref. Its Pass is computed
// against tol like any verdict and means nothing for a pair of measurements; callers read Metrics.
func Between(ref, other *recording.Recording, fan model.Params, tol Tolerance) (Verdict, error) {
	if fan.Tach.PPR == 0 {
		return Verdict{}, ErrNoTach
	}
	if err := samePlan(ref, other); err != nil {
		return Verdict{}, err
	}
	ppr := fan.Tach.PPR
	spans, ospans := ref.Spans(), other.Spans()
	measured := estimate.FromSamples(ref.Samples)
	moved := retime(other, spans, ospans)
	if len(moved.T) == 0 {
		return Verdict{}, ErrNothingToScore
	}
	rep := repeatInfo(spans, measured, ppr, tol)
	sc := &scorer{tol: tol, rep: rep, m: measured, r: moved.Resample(measured.T), ppr: ppr, fan: fan, spans: spans, cmds: ref.Cmds}
	sc.run()
	if len(sc.metrics) == 0 {
		return Verdict{}, ErrNothingToScore
	}
	if sc.skipped == nil {
		sc.skipped = []Skip{}
	}
	v := Verdict{
		Pass: true, Plan: ref.Header.Plan.Name, Holdout: false,
		Metrics: sc.metrics, Skipped: sc.skipped, Repeatability: rep,
		Tolerance:       ToleranceInfo{Source: tol.Source, Provisional: tol.Provisional},
		RecordingSHA256: ref.SHA256,
		Window:          WindowInfo{LenS: windowLen.Seconds(), StrideS: windowStride.Seconds()},
	}
	for _, x := range sc.metrics {
		v.Pass = v.Pass && x.Pass
	}
	if !v.Pass {
		v.Code = "tolerance_exceeded"
	}
	return v, nil
}
