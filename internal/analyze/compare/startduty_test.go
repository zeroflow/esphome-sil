package compare

import (
	"testing"

	"github.com/zeroflow/esphome-sil/internal/analyze/estimate"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// pulseCounts is the cumulative pulse count sampled every 50 ms from 0 to end (microseconds) for pulses at
// the given times: the shape of a board recording's count column, noise free.
func pulseCounts(end int64, pulses []int64) estimate.Counts {
	const step = 50_000
	var c estimate.Counts
	for t := int64(0); t <= end; t += step {
		n := 0
		for _, p := range pulses {
			if p <= t {
				n++
			}
		}
		c.T = append(c.T, t)
		c.N = append(c.N, float64(n))
	}
	return c
}

// evenPulses is n pulses spread evenly over (from, to].
func evenPulses(from, to int64, n int) []int64 {
	out := make([]int64, n)
	for i := range out {
		out[i] = from + (to-from)*int64(i+1)/int64(n)
	}
	return out
}

// restRampSpans is a rest of restUS microseconds followed by 6 s ramp_up spans at duty 0.02 .. 0.12.
func restRampSpans(restUS int64) []recording.Span {
	spans := []recording.Span{{Seg: 0, Role: recording.RoleRest, Duty: 0, From: 0, To: restUS}}
	at := restUS
	for i := 2; i <= 12; i++ {
		spans = append(spans, recording.Span{Seg: len(spans), Role: recording.RoleRampUp,
			Duty: float64(i) / 100, From: at, To: at + 6_000_000})
		at += 6_000_000
	}
	return spans
}

// TestStartDutyFailsafeEntry pins F-01: a board recording enters its first rest from the 100 % fail-safe, the
// fan runs for the first fraction of a second and stops, and that is still a start from rest. "Running" is
// judged on the tail window of the span before the first ramp_up (estimate.Tail, 5 s), for either series.
func TestStartDutyFailsafeEntry(t *testing.T) {
	const rest = 20_000_000

	t.Run("fail-safe entry", func(t *testing.T) {
		spans := restRampSpans(rest)
		// 13 pulses in the first 0.25 s of the rest (the fail-safe), nothing until the 0.09 span, which holds 114.
		pulses := evenPulses(0, 250_000, 13)
		at09 := spans[8] // duty 0.09
		if at09.Duty != 0.09 {
			t.Fatalf("test setup: span 8 has duty %v, want 0.09", at09.Duty)
		}
		pulses = append(pulses, evenPulses(at09.From, at09.To, 114)...)
		c := pulseCounts(spans[len(spans)-1].To, pulses)

		duty, running, has := startDuty(c, spans)
		if !has || running || duty != 0.09 {
			t.Errorf("startDuty = (%v, running %v, has %v), want (0.09, false, true): the fail-safe pulses are no 'running'",
				duty, running, has)
		}
	})

	t.Run("boundary", func(t *testing.T) {
		spans := restRampSpans(rest)
		// the tail window of the rest is [15 s, 20 s]
		for _, tc := range []struct {
			name    string
			pulses  []int64
			running bool
		}{
			{"exactly 3 pulses in the tail window", []int64{16_000_000, 17_000_000, 18_000_000}, true},
			{"2 pulses in the tail window", []int64{16_000_000, 17_000_000}, false},
			{"3 pulses, one before the tail window", []int64{14_000_000, 17_000_000, 18_000_000}, false},
		} {
			c := pulseCounts(spans[len(spans)-1].To, tc.pulses)
			_, running, has := startDuty(c, spans)
			if !has || running != tc.running {
				t.Errorf("%s: running = %v, want %v", tc.name, running, tc.running)
			}
		}
	})

	t.Run("still turning", func(t *testing.T) {
		spans := restRampSpans(rest)
		// a fan that never stops turns through the whole rest and the ramp: it stays 'running' and the
		// start duty is that of the first ramp_up span.
		c := pulseCounts(spans[len(spans)-1].To, evenPulses(0, spans[len(spans)-1].To, 4000))
		duty, running, has := startDuty(c, spans)
		if !has || !running || duty != 0.02 {
			t.Errorf("startDuty = (%v, running %v, has %v), want (0.02, true, true)", duty, running, has)
		}
	})

	t.Run("short span", func(t *testing.T) {
		// a 1 s rest holds no tail window (estimate.Tail is false for a dwell of 1 s): the whole span is judged.
		spans := restRampSpans(1_000_000)
		if _, ok := estimate.Tail(spans[0].From, spans[0].To, tailNominal); ok {
			t.Fatal("test setup: a 1 s span has a tail window")
		}
		c := pulseCounts(spans[len(spans)-1].To, []int64{200_000, 400_000, 600_000})
		duty, running, has := startDuty(c, spans)
		if !has || !running || duty != 0.02 {
			t.Errorf("startDuty = (%v, running %v, has %v), want (0.02, true, true)", duty, running, has)
		}
	})
}
