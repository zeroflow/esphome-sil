package compare

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// The metric families of the rule: every metric of a verdict belongs to exactly one.
const (
	FamilySteady       = "steady"
	FamilyNear         = "near"
	FamilySteadyBias   = "steady_bias"
	FamilyT90          = "t90"
	FamilyStartLatency = "start_latency"
	FamilyDuty         = "duty"
	FamilyDutyRMS      = "duty_rms"
	FamilyRMS          = "rms"
)

// families is the order of the families in the derivation and the header.
var families = []string{FamilySteady, FamilyNear, FamilySteadyBias, FamilyT90, FamilyStartLatency, FamilyDuty, FamilyDutyRMS, FamilyRMS}

// kFamilies are the families whose k is derived; the others have no repeatability and k 0.
var kFamilies = map[string]bool{FamilySteady: true, FamilyNear: true, FamilyT90: true, FamilyDutyRMS: true, FamilyRMS: true}

// Resolutions is the smallest difference each family can tell apart: a floor is never below it.
type Resolutions struct {
	Steady       float64 `json:"steady"`
	Near         float64 `json:"near"`
	RMS          float64 `json:"rms"`
	DutyRMS      float64 `json:"duty_rms"`
	T90          float64 `json:"t90"`
	StartLatency float64 `json:"start_latency"`
	Duty         float64 `json:"duty"`
	SteadyBias   float64 `json:"steady_bias"`
}

// Rule is the pre-registration rule (PD-04, PD-05) as numbers. DeriveTolerance applies it mechanically to
// repeated recordings of one plan, so that a tolerance comes from stated constants and measured noise and from
// nothing else.
type Rule struct {
	// FloorFactor times the largest pair value is the floor, k the largest pair value over repeatability times
	// KFactor, rounded up to KStep.
	FloorFactor float64 `json:"floor_factor"`
	KFactor     float64 `json:"k_factor"`
	KStep       float64 `json:"k_step"`
	// Resolution is the floor's lower bound per family, in the family's unit.
	Resolution Resolutions `json:"resolution"`
	// MinStepSigmas and MinStepRound: t90.min_step_rpm = MinStepRound x ceil(MinStepSigmas x r_rms / MinStepRound).
	MinStepSigmas float64 `json:"min_step_sigmas"`
	MinStepRound  float64 `json:"min_step_round"`
	// ThresholdMargin is steady.threshold_margin.
	ThresholdMargin float64 `json:"threshold_margin"`
	// RoundRPM, RoundS and RoundFraction are the units a derived floor is rounded up to.
	RoundRPM      float64 `json:"round_rpm"`
	RoundS        float64 `json:"round_s"`
	RoundFraction float64 `json:"round_fraction"`
}

// CalibrationRule is the rule of PD-05, stated before any real recording was derived from.
var CalibrationRule = Rule{
	FloorFactor: 2, // a model is not expected to match a run better than a second run of the same fan does; 2x headroom for another plan on another day
	KFactor:     2, // the same headroom on the repeatability multiple
	KStep:       0.5,
	Resolution: Resolutions{
		Steady:       6,     // one count in the 5 s tail at 2 PPR
		Near:         6,     // the same estimator as steady
		RMS:          30,    // one count in a 1 s window
		DutyRMS:      30,    // the same 1 s window
		T90:          0.5,   // the t90 window stride
		StartLatency: 0.05,  // one sample period
		Duty:         0.01,  // one ramp step
		SteadyBias:   0.005, // a mean relative error has no count resolution; the value PD-05 states
	},
	MinStepSigmas:   30,   // the last 10 % of a step must be 3 sigma: 0.1 x step >= 3 x r_rms
	MinStepRound:    10,   // min_step_rpm is a round number of rpm
	ThresholdMargin: 0.03, // the probe step of fit.Identify
	RoundRPM:        1,
	RoundS:          0.01,
	RoundFraction:   0.001,
}

// PairMetric is one scored metric of one ordered pair: its family, its value (how far the two runs lie apart)
// and the repeatability the verdict would have multiplied.
type PairMetric struct {
	Name          string  `json:"name"`
	Family        string  `json:"family"`
	Value         float64 `json:"value"`
	Repeatability float64 `json:"repeatability"`
	Unit          string  `json:"unit"`
	Near          bool    `json:"near_threshold,omitempty"`
}

// PairInfo is Between(Recordings[Ref], Recordings[Other]).
type PairInfo struct {
	Ref           int          `json:"ref"`
	Other         int          `json:"other"`
	RefSHA256     string       `json:"ref_sha256"`
	OtherSHA256   string       `json:"other_sha256"`
	Metrics       []PairMetric `json:"metrics"`
	Skipped       []Skip       `json:"skipped"`
	Repeatability RepeatInfo   `json:"repeatability"`
}

// RecordingInfo is one input recording and its repeat-block r_rms (the rms class of RepeatInfo).
type RecordingInfo struct {
	SHA256       string  `json:"sha256"`
	Plan         string  `json:"plan"`
	RRMS         float64 `json:"r_rms"`
	RepeatSource string  `json:"repeat_source"`
}

// FamilyResult is the outcome of the rule for one family: the largest pair value over Metrics scored
// metrics, the largest value/repeatability ratio over those with a repeatability, and the Floor and K
// derived from them. Empty is true for a family with no metric in any pair (Floor is its resolution, K 0).
type FamilyResult struct {
	Family     string  `json:"family"`
	Metrics    int     `json:"metrics"`
	MaxValue   float64 `json:"max_value"`
	MaxRatio   float64 `json:"max_ratio"`
	Resolution float64 `json:"resolution"`
	Floor      float64 `json:"floor"`
	K          float64 `json:"k"`
	Empty      bool    `json:"empty"`
}

// Derivation is what DeriveTolerance did: the recordings, every ordered pair, the r_rms the minimum step
// came from and the per-family result. FanSHA256 is for the caller to fill (the fan file's bytes are not
// known here).
type Derivation struct {
	FanSHA256   string          `json:"fan_sha256"`
	Recordings  []RecordingInfo `json:"recordings"`
	RRMSMax     float64         `json:"r_rms_max"`
	RRMSSource  int             `json:"r_rms_source"`
	MinStepRPM  float64         `json:"min_step_rpm"`
	Pairs       []PairInfo      `json:"pairs"`
	Families    []FamilyResult  `json:"families"`
	EmptyFamily []string        `json:"empty_families"`
}

// familyOf names the family of a scored metric, or "" for a name the rule does not know.
func familyOf(m Metric) string {
	n := m.Name
	switch {
	case strings.HasPrefix(n, "steady_bias_"):
		return FamilySteadyBias
	case strings.HasPrefix(n, "steady_up_"), strings.HasPrefix(n, "steady_down_"):
		if m.NearThreshold {
			return FamilyNear
		}
		return FamilySteady
	case strings.HasPrefix(n, "t90_"):
		return FamilyT90
	case n == "start_latency":
		return FamilyStartLatency
	case n == "start_duty", n == "stop_duty":
		return FamilyDuty
	case n == "start_duty_rms", n == "stop_duty_rms":
		return FamilyDutyRMS
	case n == "rms_windowed":
		return FamilyRMS
	}
	return ""
}

// resolution is the family's resolution.
func (r Rule) resolution(f string) float64 {
	switch f {
	case FamilySteady:
		return r.Resolution.Steady
	case FamilyNear:
		return r.Resolution.Near
	case FamilySteadyBias:
		return r.Resolution.SteadyBias
	case FamilyT90:
		return r.Resolution.T90
	case FamilyStartLatency:
		return r.Resolution.StartLatency
	case FamilyDuty:
		return r.Resolution.Duty
	case FamilyDutyRMS:
		return r.Resolution.DutyRMS
	}
	return r.Resolution.RMS
}

// unit is the step a family's floor is rounded up to.
func (r Rule) unit(f string) float64 {
	switch f {
	case FamilyT90, FamilyStartLatency:
		return r.RoundS
	case FamilySteadyBias, FamilyDuty:
		return r.RoundFraction
	}
	return r.RoundRPM
}

// roundUp is x rounded up to a multiple of step (a step of the form 1/n). The 1e-9 absorbs the float error of
// x x n, so a value that is exactly on a step stays there.
func roundUp(x, step float64) float64 {
	inv := math.Round(1 / step)
	n := math.Ceil(x*inv - 1e-9)
	if n == 0 {
		return 0 // not -0: a negative zero would be written as "-0"
	}
	return n / inv
}

// minStepRPM is t90.min_step_rpm for a repeat-block r_rms.
func (r Rule) minStepRPM(rrms float64) float64 {
	n := math.Ceil(r.MinStepSigmas*rrms/r.MinStepRound - 1e-9)
	if n <= 0 {
		return 0 // not -0: a negative zero would be written as "-0"
	}
	return r.MinStepRound * n
}

// ErrNotRepeats is returned when the derived numbers do not fit a tolerance file: the recordings lie so far
// apart that they are not repeats of one run of one fan.
var ErrNotRepeats = errors.New("the recordings are not repeats of one run")

// largest values a tolerance file holds (LoadTolerance's ranges).
const (
	maxRPM      = 100000
	maxSeconds  = 600
	maxFraction = 1
	maxK        = 100
)

// derive is the rule on numbers: the tolerance and the per-family results from the pair metrics and the
// largest r_rms. It is the one place the floors and k are computed; a value outside what a tolerance file can
// hold is an error.
func derive(rule Rule, rrmsMax float64, pairs []PairInfo) (Tolerance, []FamilyResult, error) {
	by := map[string]*FamilyResult{}
	for _, f := range families {
		by[f] = &FamilyResult{Family: f, Resolution: rule.resolution(f)}
	}
	for _, p := range pairs {
		for _, m := range p.Metrics {
			fr, ok := by[m.Family]
			if !ok {
				return Tolerance{}, nil, fmt.Errorf("metric %s has the unknown family %q", m.Name, m.Family)
			}
			fr.Metrics++
			fr.MaxValue = math.Max(fr.MaxValue, m.Value)
			if kFamilies[m.Family] && m.Repeatability > 0 {
				fr.MaxRatio = math.Max(fr.MaxRatio, m.Value/m.Repeatability)
			}
		}
	}
	out := make([]FamilyResult, 0, len(families))
	for _, f := range families {
		fr := by[f]
		fr.Empty = fr.Metrics == 0
		fr.Floor = roundUp(math.Max(fr.Resolution, rule.FloorFactor*fr.MaxValue), rule.unit(f))
		if kFamilies[f] {
			fr.K = roundUp(rule.KFactor*fr.MaxRatio, rule.KStep)
		}
		out = append(out, *fr)
	}
	fl := func(f string) float64 { return by[f].Floor }
	k := func(f string) float64 { return by[f].K }
	t := Tolerance{
		Steady: SteadyTol{
			FloorRPM: fl(FamilySteady), K: k(FamilySteady), ThresholdMargin: rule.ThresholdMargin,
			NearFloorRPM: fl(FamilyNear), NearK: k(FamilyNear),
		},
		SteadyBias:   BiasTol{FloorRel: fl(FamilySteadyBias)},
		T90:          T90Tol{FloorS: fl(FamilyT90), K: k(FamilyT90), MinStepRPM: rule.minStepRPM(rrmsMax)},
		StartLatency: LatencyTol{FloorS: fl(FamilyStartLatency)},
		Duty:         DutyTol{Floor: fl(FamilyDuty)},
		DutyRMS:      DutyRMSTol{FloorRPM: fl(FamilyDutyRMS), K: k(FamilyDutyRMS)},
		RMS:          RMSTol{FloorRPM: fl(FamilyRMS), K: k(FamilyRMS)},
	}
	for _, c := range []struct {
		name     string
		v, limit float64
	}{
		{"steady.floor_rpm", t.Steady.FloorRPM, maxRPM}, {"steady.near_floor_rpm", t.Steady.NearFloorRPM, maxRPM},
		{"steady.k", t.Steady.K, maxK}, {"steady.near_k", t.Steady.NearK, maxK},
		{"steady_bias.floor_rel", t.SteadyBias.FloorRel, maxFraction},
		{"t90.floor_s", t.T90.FloorS, maxSeconds}, {"t90.k", t.T90.K, maxK}, {"t90.min_step_rpm", t.T90.MinStepRPM, maxRPM},
		{"start_latency.floor_s", t.StartLatency.FloorS, maxSeconds}, {"duty.floor", t.Duty.Floor, maxFraction},
		{"duty_rms.floor_rpm", t.DutyRMS.FloorRPM, maxRPM}, {"duty_rms.k", t.DutyRMS.K, maxK},
		{"rms.floor_rpm", t.RMS.FloorRPM, maxRPM}, {"rms.k", t.RMS.K, maxK},
	} {
		if !finite(c.v) || c.v < 0 || c.v > c.limit {
			return Tolerance{}, nil, fmt.Errorf("%w: the derived %s = %g is outside what a tolerance file holds (0 to %g)", ErrNotRepeats, c.name, c.v, c.limit)
		}
	}
	return t, out, nil
}

// DeriveTolerance applies rule to repeated recordings of one plan: it scores every ordered pair through
// Between, takes r_rms of the repeat block of each recording for the minimum t90 step, and derives the
// tolerance (Provisional false) and the Derivation that shows how. The pairs are scored with the built-in
// tolerance but for the minimum step and the margin, which only select the steps and near-threshold points
// that are scored; the floors and k of that tolerance never enter a Value.
func DeriveTolerance(recs []*recording.Recording, fan model.Params, rule Rule) (Tolerance, Derivation, error) {
	if len(recs) < 2 {
		return Tolerance{}, Derivation{}, errors.New("a tolerance is derived from two or more recordings of the same plan")
	}
	if fan.Tach.PPR == 0 {
		return Tolerance{}, Derivation{}, ErrNoTach
	}
	d := Derivation{}
	for i, rec := range recs {
		ri := repeatInfo(rec.Spans(), estimate.FromSamples(rec.Samples), fan.Tach.PPR, DefaultTolerance)
		d.Recordings = append(d.Recordings, RecordingInfo{
			SHA256: rec.SHA256, Plan: rec.Header.Plan.Name, RRMS: ri.RMS, RepeatSource: ri.Source,
		})
		if ri.RMS > d.RRMSMax {
			d.RRMSMax, d.RRMSSource = ri.RMS, i
		}
	}
	d.MinStepRPM = rule.minStepRPM(d.RRMSMax)

	working := DefaultTolerance
	working.Source = "derive"
	working.T90.MinStepRPM = d.MinStepRPM
	working.Steady.ThresholdMargin = rule.ThresholdMargin
	for i := range recs {
		for j := range recs {
			if i == j {
				continue
			}
			v, err := Between(recs[i], recs[j], fan, working)
			if err != nil {
				return Tolerance{}, Derivation{}, fmt.Errorf("recordings %d and %d: %w", i+1, j+1, err)
			}
			p := PairInfo{
				Ref: i, Other: j, RefSHA256: recs[i].SHA256, OtherSHA256: recs[j].SHA256,
				Skipped: v.Skipped, Repeatability: v.Repeatability,
			}
			for _, m := range v.Metrics {
				f := familyOf(m)
				if f == "" {
					return Tolerance{}, Derivation{}, fmt.Errorf("metric %s belongs to no family of the rule", m.Name)
				}
				p.Metrics = append(p.Metrics, PairMetric{
					Name: m.Name, Family: f, Value: m.Value, Repeatability: m.Repeatability, Unit: m.Unit, Near: m.NearThreshold,
				})
			}
			d.Pairs = append(d.Pairs, p)
		}
	}
	tol, fams, err := derive(rule, d.RRMSMax, d.Pairs)
	if err != nil {
		return Tolerance{}, Derivation{}, err
	}
	d.Families = fams
	d.EmptyFamily = []string{}
	for _, f := range fams {
		if f.Empty {
			d.EmptyFamily = append(d.EmptyFamily, f.Family)
		}
	}
	return tol, d, nil
}

// Header is the comment block MarshalTolerance writes above a derived tolerance: the rule, the result per
// family and the sha256 of the fan and of every recording the numbers came from.
func (d Derivation) Header(rule Rule) []string {
	g := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	m := func(v float64) string { return strconv.FormatFloat(v, 'g', 4, 64) } // a measured value, four digits
	h := []string{
		"Pre-registered tolerance, derived by `sil fan-analyze repeat` (rule PD-05); commit it before the hold-out is recorded (F-09).",
		fmt.Sprintf("Rule: floor = max(resolution, %s x the largest value of the family over every ordered pair of the recordings), rounded up (rpm to %s, s to %s, fraction to %s).",
			g(rule.FloorFactor), g(rule.RoundRPM), g(rule.RoundS), g(rule.RoundFraction)),
		fmt.Sprintf("      k = %s x the largest value/repeatability of the family, rounded up to %s; 0 for start_latency, duty and steady_bias.", g(rule.KFactor), g(rule.KStep)),
		fmt.Sprintf("      t90.min_step_rpm = %s x ceil(%s x the largest repeat-block r_rms / %s) = %s (r_rms %s of recording %d); steady.threshold_margin = %s.",
			g(rule.MinStepRound), g(rule.MinStepSigmas), g(rule.MinStepRound), g(d.MinStepRPM), m(d.RRMSMax), d.RRMSSource+1, g(rule.ThresholdMargin)),
	}
	for _, f := range d.Families {
		line := fmt.Sprintf("  %-13s resolution %s, largest value %s over %d metrics -> floor %s, k %s", f.Family, g(f.Resolution), m(f.MaxValue), f.Metrics, g(f.Floor), g(f.K))
		if f.Empty {
			line += " (no metric: resolution, k 0)"
		}
		h = append(h, line)
	}
	h = append(h, "fan sha256: "+d.FanSHA256)
	for i, r := range d.Recordings {
		h = append(h, fmt.Sprintf("recording %d sha256: %s", i+1, r.SHA256))
	}
	return h
}

// MarshalTolerance writes t as a schema 1 tolerance file in the order LoadTolerance reads it, with header as
// leading `#` comment lines (a header line with line breaks becomes several). It refuses a value that is not
// finite. LoadTolerance of the result gives back t, with Source and SHA256 set from the file.
func MarshalTolerance(t Tolerance, header []string) ([]byte, error) {
	var b bytes.Buffer
	for _, h := range header {
		for _, line := range strings.Split(h, "\n") {
			if line == "" {
				b.WriteString("#\n")
			} else {
				b.WriteString("# " + line + "\n")
			}
		}
	}
	var bad []string
	num := func(name string, v float64) string {
		if !finite(v) {
			bad = append(bad, name)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	kv := func(table, key string, v float64) {
		fmt.Fprintf(&b, "%s = %s\n", key, num(table+"."+key, v))
	}
	fmt.Fprintf(&b, "schema = %d\nprovisional = %t\n", ToleranceSchema, t.Provisional)

	b.WriteString("\n[steady]\n")
	kv("steady", "floor_rpm", t.Steady.FloorRPM)
	kv("steady", "floor_rel", t.Steady.FloorRel)
	kv("steady", "k", t.Steady.K)
	kv("steady", "threshold_margin", t.Steady.ThresholdMargin)
	kv("steady", "near_floor_rpm", t.Steady.NearFloorRPM)
	kv("steady", "near_floor_rel", t.Steady.NearFloorRel)
	kv("steady", "near_k", t.Steady.NearK)

	b.WriteString("\n[steady_bias]\n")
	kv("steady_bias", "floor_rel", t.SteadyBias.FloorRel)
	kv("steady_bias", "k", t.SteadyBias.K)

	b.WriteString("\n[t90]\n")
	kv("t90", "floor_s", t.T90.FloorS)
	kv("t90", "floor_rel", t.T90.FloorRel)
	kv("t90", "k", t.T90.K)
	kv("t90", "min_step_rpm", t.T90.MinStepRPM)

	b.WriteString("\n[start_latency]\n")
	kv("start_latency", "floor_s", t.StartLatency.FloorS)
	kv("start_latency", "k", t.StartLatency.K)

	b.WriteString("\n[duty]\n")
	kv("duty", "floor", t.Duty.Floor)
	kv("duty", "k", t.Duty.K)

	b.WriteString("\n[duty_rms]\n")
	kv("duty_rms", "floor_rpm", t.DutyRMS.FloorRPM)
	kv("duty_rms", "k", t.DutyRMS.K)

	b.WriteString("\n[rms]\n")
	kv("rms", "floor_rpm", t.RMS.FloorRPM)
	kv("rms", "k", t.RMS.K)

	if len(bad) > 0 {
		return nil, fmt.Errorf("the tolerance has values that are not finite: %s", strings.Join(bad, ", "))
	}
	return b.Bytes(), nil
}
