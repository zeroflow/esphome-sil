package measure

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// GapLimits are the limits of the gap rule (D-15, RESEARCH Q10): when a recording is a measurement and when a
// lossy or contaminated one is only evidence of a failed run. Every comparison is strict "over": a value exactly
// at a limit passes.
type GapLimits struct {
	// MaxFraction is the largest share of expected samples that may be missing.
	MaxFraction float64
	// MaxHole is the longest single hole (missing samples x sample period).
	MaxHole time.Duration
	// TransientStep is the smallest plan duty change (to the previous segment) that makes the start of a segment
	// a transient; smaller changes (the 1 % ramp stairs) are exempt. TransientAfter is how long after the
	// change a hole counts (estimate.Settle plus the 1 s rms window).
	TransientStep  float64
	TransientAfter time.Duration
}

// DefaultGapLimits are the starting values of RESEARCH Q10, kept by 07-SPIKES S2 (0 holes in 47,840 records, so
// they are guard rails for a worse link, not tuned numbers).
var DefaultGapLimits = GapLimits{MaxFraction: 0.02, MaxHole: time.Second, TransientStep: 0.05, TransientAfter: 2 * time.Second}

// EntryDuty is the duty a board holds before segment 0: the preflight's 100 % hold (queued under PreflightSeg),
// which the preflight ends with X, the host's stop that holds 100 % (MEAS-02). It is not the idle level of a board
// on its own: boot, disconnect and end of plan idle at 0 % (change meter-idle-zero). A recording enters its
// first segment from it, so the first segment is a step from EntryDuty for the gap rule and a first rest is
// entered from full speed (F-01). Any rule about how a recording is entered must read this constant, not add another.
const EntryDuty = 1.0

// Gap rules, the Rule of a GapViolation.
const (
	RuleFraction  = "fraction"
	RuleHole      = "hole"
	RuleTransient = "transient"
	RuleOtherPort = "other_port"
	RuleReset     = "reset"
)

// GapViolation is one reason a recording is not a measurement. Seg is the plan segment it concerns (-1 for none
// in particular); FromUS and ToUS are the device time range in microseconds (0 for a violation without one).
type GapViolation struct {
	Rule, Msg    string
	Seg          int
	FromUS, ToUS int64
}

// Hole is a run of missing samples between two kept ones: Missing records, from the first missing sample's
// time to the last one's, in device microseconds.
type Hole struct {
	Missing      int
	FromUS, ToUS int64
}

// Holes lists the holes of a recording, in device time order. A hole is where the sequence number of two
// consecutive samples differs by more than one; the recording never fills it (D-15).
func Holes(rec *recording.Recording) []Hole {
	period := rec.SamplePeriod().Microseconds()
	var out []Hole
	for i := 1; i < len(rec.Samples); i++ {
		prev, cur := rec.Samples[i-1], rec.Samples[i]
		if k := cur.Seq - prev.Seq - 1; k > 0 {
			out = append(out, Hole{Missing: int(k), FromUS: prev.T + period, ToUS: cur.T - period})
		}
	}
	return out
}

// CheckGaps applies the gap rule to a complete recording that has been read back, with what the run saw beyond
// it. It returns the violations sorted by device time; none means the recording is a measurement. Rules:
//
//	fraction   missing samples over MaxFraction of the expected ones (kept plus missing)
//	hole       one hole longer than MaxHole
//	transient  a hole that overlaps [cmd.T - period, cmd.T + TransientAfter] of a segment whose plan duty
//	           differs from the previous segment's by at least TransientStep (the first segment is entered from
//	           EntryDuty and is judged like any other)
//	other_port a count increase on a port other than port during the run (the wrong port, crosstalk)
//	reset      the board's device time or a count went back (a restart)
//
// The device-time or count going back inside the chosen port's own samples is already refused by the reader.
func CheckGaps(rec *recording.Recording, stats BoardStats, port int, l GapLimits) []GapViolation {
	var out []GapViolation
	period := rec.SamplePeriod()
	holes := Holes(rec)
	origin := int64(0)
	if len(rec.Cmds) > 0 {
		origin = rec.Cmds[0].T
	}

	missing := 0
	for _, h := range holes {
		missing += h.Missing
	}
	if expected := len(rec.Samples) + missing; expected > 0 {
		if frac := float64(missing) / float64(expected); frac > l.MaxFraction {
			out = append(out, GapViolation{Rule: RuleFraction, Seg: -1, FromUS: origin,
				Msg: fmt.Sprintf("%d of %d samples are missing (%.2f %%), over the limit of %.2f %%", missing, expected, frac*100, l.MaxFraction*100)})
		}
	}

	spans := rec.Spans()
	segAt := func(t int64) int {
		seg := -1
		for _, s := range spans {
			if s.From <= t {
				seg = s.Seg
			}
		}
		return seg
	}
	for _, h := range holes {
		if length := time.Duration(h.Missing) * period; length > l.MaxHole {
			out = append(out, GapViolation{Rule: RuleHole, Seg: segAt(h.FromUS), FromUS: h.FromUS, ToUS: h.ToUS,
				Msg: fmt.Sprintf("a hole of %d samples (%s) is longer than the limit of %s", h.Missing, length, l.MaxHole)})
		}
	}

	// A step to a new duty is a transient: its first TransientAfter must be unbroken. Segment 0 is a step from
	// EntryDuty, like any other.
	lo, hi := period.Microseconds(), l.TransientAfter.Microseconds()
	for i := range rec.Cmds {
		cur := rec.Header.Plan.Segments[rec.Cmds[i].Seg]
		prevDuty := EntryDuty
		if i > 0 {
			prevDuty = rec.Header.Plan.Segments[rec.Cmds[i-1].Seg].Duty
		}
		if math.Abs(cur.Duty-prevDuty) < l.TransientStep-1e-9 {
			continue
		}
		w0, w1 := rec.Cmds[i].T-lo, rec.Cmds[i].T+hi
		for _, h := range holes {
			if h.FromUS <= w1 && h.ToUS >= w0 {
				out = append(out, GapViolation{Rule: RuleTransient, Seg: rec.Cmds[i].Seg, FromUS: h.FromUS, ToUS: h.ToUS,
					Msg: fmt.Sprintf("a hole of %d samples overlaps the %s after the step from duty %g to %g at segment %d",
						h.Missing, l.TransientAfter, prevDuty, cur.Duty, rec.Cmds[i].Seg)})
			}
		}
	}

	for i, n := range stats.OtherPulses {
		if i != port-1 && n > 0 {
			plural := "s"
			if n == 1 {
				plural = ""
			}
			out = append(out, GapViolation{Rule: RuleOtherPort, Seg: -1, FromUS: origin,
				Msg: fmt.Sprintf("port %d counted %d pulse%s during the run, but only port %d is measured (the wrong port or crosstalk)", i+1, n, plural, port)})
		}
	}
	if stats.Reset != "" {
		out = append(out, GapViolation{Rule: RuleReset, Seg: -1, FromUS: origin, Msg: "the board restarted: " + stats.Reset})
	}

	sort.SliceStable(out, func(a, b int) bool { return out[a].FromUS < out[b].FromUS })
	return out
}

// GapSummary is what the result of a run reports about the holes of its recording.
type GapSummary struct {
	// Holes is the number of holes, Missing the number of samples missing in them, Fraction the missing share
	// of the expected samples, LongestS the longest hole in seconds.
	Holes, Missing int
	Fraction       float64
	LongestS       float64
}

// SummariseGaps describes the holes of rec.
func SummariseGaps(rec *recording.Recording) GapSummary {
	var g GapSummary
	period := rec.SamplePeriod()
	longest := 0
	for _, h := range Holes(rec) {
		g.Holes++
		g.Missing += h.Missing
		longest = max(longest, h.Missing)
	}
	if expected := len(rec.Samples) + g.Missing; expected > 0 {
		g.Fraction = float64(g.Missing) / float64(expected)
	}
	g.LongestS = (time.Duration(longest) * period).Seconds()
	return g
}

// CrossCheckPPR is the pulses per revolution the stock reading is compared at (the tach convention of the
// board, S0).
const CrossCheckPPR = 2

// crossCheckSkip is the start of a top segment that is not read: the fan is still rising (estimate.Settle plus
// the stock sensor's own 1 s gate and a margin).
const crossCheckSkip = 5 * time.Second

// minCrossReadings is the fewest stock readings a difference is reported from.
const minCrossReadings = 3

// CrossCheckEntry compares, for one top segment, the stock pulse counter of the chosen port with the device
// count rate over the same tail (D-16, MEAS-03). Readings is the number of stock readings used; the other
// fields are nil when there are fewer than 3 of them (StockRPM, DiffPct) or no count rate (CountRPM).
type CrossCheckEntry struct {
	Seg                         int
	Readings                    int
	StockRPM, CountRPM, DiffPct *float64
}

// CrossCheck reports, for every segment of role top, the mean of the stock readings of port whose device time
// lies in (From + 5 s, To] against the count rate over [From + 5 s, To]. diff_pct is (stock - count) / count
// x 100. It is reported only; the fit does not use it. The stock readings are host-timed (placed after the last
// sample that came before them), so a difference of a few percent in a settled segment is expected.
func CrossCheck(rec *recording.Recording, stats BoardStats, port, ppr int) []CrossCheckEntry {
	counts := estimate.FromSamples(rec.Samples)
	out := []CrossCheckEntry{}
	for _, sp := range rec.Spans() {
		if sp.Role != recording.RoleTop {
			continue
		}
		from := sp.From + crossCheckSkip.Microseconds()
		var sum float64
		n := 0
		for _, r := range stats.Stock {
			if r.Port == port && r.AfterT > from && r.AfterT <= sp.To {
				sum += float64(r.RPM)
				n++
			}
		}
		e := CrossCheckEntry{Seg: sp.Seg, Readings: n}
		var count float64
		haveCount := false
		if c, ok := estimate.Rate(counts, from, sp.To, ppr); ok {
			count, haveCount = c, true
			e.CountRPM = &count
		}
		if n >= minCrossReadings {
			mean := sum / float64(n)
			e.StockRPM = &mean
			if haveCount && count > 0 {
				d := (mean - count) / count * 100
				e.DiffPct = &d
			}
		}
		out = append(out, e)
	}
	return out
}
