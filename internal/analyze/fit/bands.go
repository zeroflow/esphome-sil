package fit

import (
	"fmt"
	"math"
	"slices"
	"strings"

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

// KnownMissSlack is the fraction of a row's band that a carried miss (KnownMiss) may lie beyond its recorded value,
// so the carry covers the run-to-run jitter of the host leg and nothing wider (WR-02 of the 07.1 review). It is
// not a recovery band and is never tuned: the P-09 bands above stay as they are.
const KnownMissSlack = 0.1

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
		{"dynamics.tau2_s", fitted.Tau2, truth.Tau2},
		{"dynamics.lag_speed_exp", fitted.LagSpeedExp, truth.LagSpeedExp},
	} {
		if c.want == 0 {
			continue // an optional value the truth does not use: nothing to recover
		}
		band := TauBand * c.want
		rel := math.Abs(c.got-c.want) / c.want
		why := ""
		if rel > TauBand {
			why = fmt.Sprintf("more than %.0f %% from the truth: %.1f %%", TauBand*100, rel*100)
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

// JudgedPaths are the nine paths a recovery of a known fan judges, in the order of RecoveryRows: the stop and start
// duty, the start delay, the three taus, both curves and the tach noise. Their provenance paths are the ones fit.go
// writes (curve.up and curve.down are one provenance path each, not one per point).
var JudgedPaths = []string{
	"stop.duty", "start.duty", "start.delay_s",
	"dynamics.tau_up_s", "dynamics.tau_down_s", "dynamics.coast_tau_s",
	"curve.up", "curve.down", "tach.noise_rpm",
}

// ProvenanceRows is the honesty check of a fit judged against a truth that is also its base (the offline twin and
// the host leg of ANLZ-07): an unobservable path keeps the base's value, which here is the truth, and passes any band
// (CONTEXT D-05, P-13). It returns one row per JudgedPaths entry, in that order, with Path "provenance:" plus the
// path and NaN truth and fitted values, missed unless the fit wrote the path measured. A missed row's Why starts
// `provenance "<kind>", want measured:` and ends with the fit's reason when it gave one. It is never applied to a
// real recording, whose thresholds stay pinned unobservable (F-02 residual).
func ProvenanceRows(fitted model.Params, res Result) []Row {
	rows := make([]Row, 0, len(JudgedPaths))
	for _, path := range JudgedPaths {
		r := Row{Miss: Miss{Path: "provenance:" + path, Truth: math.NaN(), Fitted: math.NaN()}}
		if k := provKindOf(fitted, path); k != model.KindMeasured {
			reason, _ := unobservableReasonOf(res, path)
			r.Missed = true
			r.Why = fmt.Sprintf("provenance %q, want measured: %s", k, reason)
		}
		rows = append(rows, r)
	}
	return rows
}

// KnownMiss is a miss a leg carries as a named item. Fitted is the value the recorded run wrote for the path, or
// NaN for a value-less row (ProvenanceRows, the flat-and-measured rows of RecoveryRows). WhyPrefix is the kind of
// the miss, the start of the row's Why (for example `provenance "unobservable", want measured:`); a listed miss
// whose Why no longer starts with it has changed kind. WhyPrefix must not be empty: ClassifyRecovery rejects an
// entry without it, because an entry that names no kind carries any miss on the path.
type KnownMiss struct {
	Path      string
	Fitted    float64
	WhyPrefix string
}

// ClassifyRecovery sorts the missed rows of a recovery table (RecoveryRows and ProvenanceRows). knownLines: the
// misses the list carries. A listed miss is known when its Why starts with the entry's WhyPrefix, and its fitted
// value lies on the recorded side of the truth and no further out than the recorded value plus KnownMissSlack of
// the row's band (a value between the truth and the recorded one is known: it is better, and may still be out of
// band). unexpected: every other miss, a known one that has got worse or changed side of the truth, one whose Why
// does not start with its WhyPrefix (" (known miss changed kind)"), one whose entry and row disagree on having a
// value, an entry without a WhyPrefix, and every row whose value is NaN or infinite while the other is finite (a
// NaN fitted value is neither known nor cleared; RecoveryRows reads it as within band). cleared: a known path whose
// row is within its band now. It is shared by the offline twin, the hold-fan check of the fit tests and the e2e host
// leg; the lists end empty when nothing is carried, and the mechanism stays for future carried items.
func ClassifyRecovery(rows []Row, known []KnownMiss) (knownLines, unexpected, cleared []string) {
	byPath := make(map[string]KnownMiss, len(known))
	for _, k := range known {
		if k.WhyPrefix == "" {
			unexpected = append(unexpected, fmt.Sprintf("%s: carried without its kind (empty WhyPrefix)", k.Path))
			continue
		}
		byPath[k.Path] = k
	}
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	for _, r := range rows {
		k, isKnown := byPath[r.Path]
		line := fmt.Sprintf("%s: truth %g, fitted %g, band %g", r.Path, r.Truth, r.Fitted, r.Band)
		if r.Why != "" {
			line += ": " + r.Why
		}
		valued := finite(r.Truth) && finite(r.Fitted)
		valueless := math.IsNaN(r.Truth) && math.IsNaN(r.Fitted)
		if !valued && !valueless {
			unexpected = append(unexpected, line+" (value not finite, not judged)")
			continue
		}
		if !r.Missed {
			if isKnown {
				cleared = append(cleared, r.Path)
			}
			continue
		}
		if !isKnown {
			unexpected = append(unexpected, line)
			continue
		}
		if !strings.HasPrefix(r.Why, k.WhyPrefix) {
			unexpected = append(unexpected, line+" (known miss changed kind)")
			continue
		}
		if valueless {
			if !math.IsNaN(k.Fitted) {
				unexpected = append(unexpected, line+" (known miss entry and row disagree on having a value)")
				continue
			}
			knownLines = append(knownLines, line)
			continue
		}
		if !finite(k.Fitted) {
			unexpected = append(unexpected, line+" (known miss entry and row disagree on having a value)")
			continue
		}
		recorded, current, slack := k.Fitted-r.Truth, r.Fitted-r.Truth, KnownMissSlack*r.Band
		low, high := math.Min(0, recorded)-slack, math.Max(0, recorded)+slack
		if low <= current && current <= high {
			knownLines = append(knownLines, line)
			continue
		}
		what := "got worse"
		if recorded != 0 && (current < 0) != (recorded < 0) {
			what = "changed side of the truth"
		}
		unexpected = append(unexpected, fmt.Sprintf("%s (known miss %s: recorded fitted %g, allowed fitted %g to %g)",
			line, what, k.Fitted, r.Truth+low, r.Truth+high))
	}
	return knownLines, unexpected, cleared
}
