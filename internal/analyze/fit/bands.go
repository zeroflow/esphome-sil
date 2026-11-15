package fit

import (
	"fmt"
	"math"
	"slices"

	"github.com/zeroflow/esphome-sil/internal/model"
)

// The recovery bands of Phase 6 (D-22, as amended by D-23 and D-29), exported so that every leg of ANLZ-07 judges a
// fit of a synthetic recording against the same numbers: the fit package's own recovery tests (a simulated
// board, plain or quantised to 11 bits) and the end-to-end host leg (the measuring firmware on the ESPHome host
// platform, recorded by the real `sil fan-analyze run`). They are fixed by the maintainer and never tuned, and
// they never gate a fit of a real recording (SC6, D-34): a synthetic fit that stays within them says the
// machinery recovers a known fan, nothing about a real one.
const (
	// TauBand is the relative band of tau_up, tau_down and coast_tau (15 %).
	TauBand = 0.15
	// DelayBand is the absolute band of the start delay in seconds.
	DelayBand = 0.2
	// NoiseBand is the relative band of the tach noise (30 %).
	NoiseBand = 0.3
	// RampStep is the duty of one ramp step of the default plan, and the band of the start and the stop duty.
	RampStep = 0.01

	// StrictBandRPM and StrictBandFrac make the band of a curve point away from a threshold: the larger of 30 rpm and 3 %
	// of the true rpm.
	StrictBandRPM  = 30.0
	StrictBandFrac = 0.03
	// RelaxedBandRPM and RelaxedBandFrac make the band of a curve point within one ramp step of the true start or
	// stop duty (D-29): the larger of 60 rpm and 10 % of the true rpm.
	RelaxedBandRPM  = 60.0
	RelaxedBandFrac = 0.10
)

// bandEps is the tolerance of the float comparisons of the bands (0.19 - 0.18 is 0.010000000000000009).
const bandEps = 1e-9

// CurveBand is the band, in rpm, a fitted curve point at duty must lie in around the true rpm (D-22, D-23, D-29):
// a point within one ramp step of the true start or stop duty gets the relaxed band, every other point the strict
// one.
func CurveBand(duty, trueRPM float64, truth model.Params) float64 {
	if math.Abs(duty-truth.StartDuty) <= RampStep+bandEps || math.Abs(duty-truth.MinDuty) <= RampStep+bandEps {
		return math.Max(RelaxedBandRPM, RelaxedBandFrac*trueRPM)
	}
	return math.Max(StrictBandRPM, StrictBandFrac*trueRPM)
}

// Miss is one value of a fit that is outside its recovery band, or whose provenance is wrong. Band is the half
// width of the band in the unit of the value (a fraction of the truth for the taus is already turned into
// seconds, the delay is in seconds, the duties are duties, the curve points rpm); Why says what is wrong in a
// sentence.
type Miss struct {
	Path                string
	Truth, Fitted, Band float64
	Why                 string
}

// Row is one line of the recovery table: every judged value with its truth, fitted value and band, whether or not
// it is a miss.
type Row struct {
	Miss
	Missed bool
}

// RecoveryRows judges a fit of a synthetic recording against the known truth and returns one row per judged value,
// in a fixed order: the three taus, the start delay, the start and stop duty (the stop duty also has to be written
// measured, SC3: the default plan observes the stop of a fan that stops), the noise, every point of both curves,
// and a last row per value the flatness rule reports flat but the fit marks measured. fitted is res.Params; it is
// passed on its own so a caller can judge a recording's fit against more than one truth.
func RecoveryRows(truth, fitted model.Params, res Result) []Row {
	var rows []Row
	add := func(path string, tr, got, band float64, miss bool, why string) {
		rows = append(rows, Row{Miss: Miss{Path: path, Truth: tr, Fitted: got, Band: band, Why: why}, Missed: miss})
	}
	for _, c := range []struct {
		path      string
		got, want float64
	}{
		{"dynamics.tau_up_s", fitted.TauUp, truth.TauUp},
		{"dynamics.tau_down_s", fitted.TauDown, truth.TauDown},
		{"dynamics.coast_tau_s", fitted.CoastTau, truth.CoastTau},
	} {
		band := TauBand * c.want
		rel := math.Abs(c.got-c.want) / c.want
		why := ""
		if rel > TauBand {
			why = fmt.Sprintf("%.1f %% from the truth (band %.0f %%)", rel*100, TauBand*100)
		}
		add(c.path, c.want, c.got, band, why != "", why)
	}

	d, want := fitted.StartDelay.Seconds(), truth.StartDelay.Seconds()
	why := ""
	if math.Abs(d-want) > DelayBand+bandEps {
		why = fmt.Sprintf("%.3f s from the truth (band %g s)", math.Abs(d-want), DelayBand)
	}
	add("start.delay_s", want, d, DelayBand, why != "", why)

	why = ""
	if math.Abs(fitted.StartDuty-truth.StartDuty) > RampStep+bandEps {
		why = fmt.Sprintf("more than one ramp step (%g) from the truth", RampStep)
	}
	add("start.duty", truth.StartDuty, fitted.StartDuty, RampStep, why != "", why)

	why = ""
	if k := provKindOf(fitted, "stop.duty"); k != model.KindMeasured {
		r, _ := unobservableReasonOf(res, "stop.duty")
		why = fmt.Sprintf("provenance %q, want measured: the default plan observes the stop (SC3); %s", k, r)
	} else if math.Abs(fitted.MinDuty-truth.MinDuty) > RampStep+bandEps {
		why = fmt.Sprintf("more than one ramp step (%g) from the truth", RampStep)
	}
	add("stop.duty", truth.MinDuty, fitted.MinDuty, RampStep, why != "", why)

	band := NoiseBand * truth.Tach.NoiseRPM
	why = ""
	if math.Abs(fitted.Tach.NoiseRPM-truth.Tach.NoiseRPM) > band {
		why = fmt.Sprintf("more than %.0f %% from the truth", NoiseBand*100)
	}
	add("tach.noise_rpm", truth.Tach.NoiseRPM, fitted.Tach.NoiseRPM, band, why != "", why)

	for _, c := range []struct {
		dir       string
		got, want model.Curve
	}{{"up", fitted.Curve.Up, truth.Curve.Up}, {"down", fitted.Curve.Down, truth.Curve.Down}} {
		for _, pt := range c.got {
			tr := c.want.At(pt.Duty)
			band := CurveBand(pt.Duty, tr, truth)
			kind := "strict"
			if band != math.Max(StrictBandRPM, StrictBandFrac*tr) {
				kind = "relaxed, D-29"
			}
			why := ""
			if math.Abs(pt.RPM-tr) > band {
				why = fmt.Sprintf("off by %.0f rpm (%s band)", pt.RPM-tr, kind)
			}
			add(fmt.Sprintf("curve.%s@%g", c.dir, pt.Duty), tr, pt.RPM, band, why != "", why)
		}
	}

	for _, id := range res.Identifiability {
		if id.Flat && slices.Contains(res.Measured, id.Path) {
			add(id.Path, math.NaN(), math.NaN(), 0, true, fmt.Sprintf("flat (%s) and marked measured", id.Reason))
		}
	}
	return rows
}

// CheckRecovery is the list of values RecoveryRows finds outside their band: empty when the fit recovered the
// truth. A flat entry marked measured is a miss of the honesty rule, not of a band (its truth and fitted values
// are NaN).
func CheckRecovery(truth, fitted model.Params, res Result) []Miss {
	var out []Miss
	for _, r := range RecoveryRows(truth, fitted, res) {
		if r.Missed {
			out = append(out, r.Miss)
		}
	}
	return out
}

// provKindOf is the provenance kind written for path, "" when there is none.
func provKindOf(p model.Params, path string) string {
	for _, e := range p.Provenance {
		if e.Path == path {
			return e.Kind
		}
	}
	return ""
}

// unobservableReasonOf is the reason the fit gave for calling path unobservable.
func unobservableReasonOf(res Result, path string) (string, bool) {
	for _, f := range res.Unobservable {
		if f.Path == path {
			return f.Reason, true
		}
	}
	return "", false
}
