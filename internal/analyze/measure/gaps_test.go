package measure

import (
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
)

// gapRec builds a recording of a plan of the given duties (one segment each, dwell seconds each) at a 50 ms
// period, with the sample seqs in missing left out. Cmd i takes effect at i x dwell seconds + 1 s, so cmd 0
// is not at device time zero.
func gapRec(duties []float64, dwellS float64, missing map[int64]bool) *recording.Recording {
	const periodUS = 50_000
	const originUS = 1_000_000
	plan := recording.Plan{Name: "g"}
	rec := &recording.Recording{Header: recording.Header{SampleMS: 50, Plan: plan}}
	for i, d := range duties {
		role := recording.RoleStep
		rec.Header.Plan.Segments = append(rec.Header.Plan.Segments, recording.Segment{Role: role, Duty: d, DwellS: dwellS})
		rec.Cmds = append(rec.Cmds, recording.Cmd{K: "cmd", Seg: i, T: originUS + int64(float64(i)*dwellS*1e6), Duty: d})
	}
	n := int64(float64(len(duties)) * dwellS * 1e6 / periodUS)
	for k := int64(1); k <= n; k++ {
		if missing[k] {
			continue
		}
		rec.Samples = append(rec.Samples, recording.Sample{K: "s", Seq: 100 + k, T: originUS + k*periodUS, N: k})
	}
	return rec
}

// holeOf is the set of sample numbers from..from+n-1 (k = 1 is the sample 50 ms after cmd 0), as a missing set.
func holeOf(from, n int64) map[int64]bool {
	m := map[int64]bool{}
	for k := from; k < from+n; k++ {
		m[k] = true
	}
	return m
}

func rules(v []GapViolation) []string {
	var out []string
	for _, x := range v {
		out = append(out, x.Rule)
	}
	return out
}

func wantRules(t *testing.T, got []GapViolation, want ...string) {
	t.Helper()
	g := strings.Join(rules(got), ",")
	if g != strings.Join(want, ",") {
		t.Errorf("rules = [%s], want [%s]: %+v", g, strings.Join(want, ","), got)
	}
}

// TestCheckGaps pins both sides of every limit of the gap rule (D-15, RESEARCH Q10).
func TestCheckGaps(t *testing.T) {
	steady := []float64{0.5, 0.5, 0.5, 0.5, 0.5} // 5 segments of 20 s: 2000 expected samples at 50 ms
	l := DefaultGapLimits

	t.Run("clean", func(t *testing.T) {
		wantRules(t, CheckGaps(gapRec(steady, 20, nil), BoardStats{}, 1, l))
	})

	t.Run("fraction at the limit passes and one sample more fails", func(t *testing.T) {
		// 2000 expected samples, 2 % is 40: eight holes of five samples, spread over steady stretches.
		var miss = map[int64]bool{}
		for i := range int64(8) {
			for k := range int64(5) {
				miss[300+i*200+k] = true
			}
		}
		wantRules(t, CheckGaps(gapRec(steady, 20, miss), BoardStats{}, 1, l)) // exactly 40 of 2000
		miss[1990] = true                                                     // a 41st, away from every other hole
		v := CheckGaps(gapRec(steady, 20, miss), BoardStats{}, 1, l)
		wantRules(t, v, "fraction")
		if !strings.Contains(v[0].Msg, "41 of 2000") {
			t.Errorf("message %q does not give the counts", v[0].Msg)
		}
	})

	t.Run("hole of exactly the maximum passes and one period more fails", func(t *testing.T) {
		wantRules(t, CheckGaps(gapRec(steady, 20, holeOf(500, 20)), BoardStats{}, 1, l)) // 20 x 50 ms = 1 s
		v := CheckGaps(gapRec(steady, 20, holeOf(500, 21)), BoardStats{}, 1, l)
		wantRules(t, v, "hole")
		if v[0].FromUS != 1_000_000+500*50_000 || v[0].ToUS != 1_000_000+520*50_000 {
			t.Errorf("hole spans %d..%d us", v[0].FromUS, v[0].ToUS)
		}
	})

	t.Run("transient: a hole in the 2 s after a duty step fails", func(t *testing.T) {
		rec := gapRec([]float64{0.3, 0.7, 0.7}, 20, nil)
		// cmd 1 is at 21 s; its window is [20.95 s, 23 s]; a 3-sample hole starting 1.5 s after the step.
		step1 := (rec.Cmds[1].T - rec.Cmds[0].T) / 50_000 // samples from cmd 0 to cmd 1
		v := CheckGaps(gapRec([]float64{0.3, 0.7, 0.7}, 20, holeOf(step1+30, 3)), BoardStats{}, 1, l)
		wantRules(t, v, "transient")
		if v[0].Seg != 1 {
			t.Errorf("violation names segment %d, want 1", v[0].Seg)
		}
	})

	t.Run("transient: the same hole in a 0.30 to 0.31 stair passes", func(t *testing.T) {
		rec := gapRec([]float64{0.30, 0.31, 0.31}, 20, nil)
		step1 := (rec.Cmds[1].T - rec.Cmds[0].T) / 50_000
		wantRules(t, CheckGaps(gapRec([]float64{0.30, 0.31, 0.31}, 20, holeOf(step1+30, 3)), BoardStats{}, 1, l))
	})

	t.Run("transient: a step of exactly the limit counts", func(t *testing.T) {
		// 0.35 to 0.30 is 0.04999999999999999 in floats; it is still a 0.05 step.
		rec := gapRec([]float64{0.35, 0.30, 0.30}, 20, nil)
		step1 := (rec.Cmds[1].T - rec.Cmds[0].T) / 50_000
		wantRules(t, CheckGaps(gapRec([]float64{0.35, 0.30, 0.30}, 20, holeOf(step1+10, 1)), BoardStats{}, 1, l), "transient")
	})

	t.Run("transient: window edges", func(t *testing.T) {
		duties := []float64{0.3, 0.7, 0.7}
		rec := gapRec(duties, 20, nil)
		step1 := (rec.Cmds[1].T - rec.Cmds[0].T) / 50_000 // the cmd is at sample step1 (k = step1 is on the cmd)
		// a one-sample hole at k = step1 - 2 ends 100 ms before the cmd: before cmd.T - period (50 ms): passes.
		wantRules(t, CheckGaps(gapRec(duties, 20, holeOf(step1-2, 1)), BoardStats{}, 1, l))
		// k = step1 - 1 is exactly cmd.T - period: inside the window.
		wantRules(t, CheckGaps(gapRec(duties, 20, holeOf(step1-1, 1)), BoardStats{}, 1, l), "transient")
		// the window ends 2 s after the cmd: k = step1 + 40 is exactly there, k = step1 + 41 is after.
		wantRules(t, CheckGaps(gapRec(duties, 20, holeOf(step1+40, 1)), BoardStats{}, 1, l), "transient")
		wantRules(t, CheckGaps(gapRec(duties, 20, holeOf(step1+41, 1)), BoardStats{}, 1, l))
	})

	t.Run("a hole ending 1 us before the window passes, at the window it fails", func(t *testing.T) {
		duties := []float64{0.3, 0.7, 0.7}
		rec := gapRec(duties, 20, holeOf(350, 3)) // missing k = 350..352, the last at 1 s + 352 x 50 ms
		lastMissing := int64(1_000_000 + 352*50_000)
		rec.Cmds[1].T = lastMissing + 50_000 + 1 // the window starts 1 us after the hole's last sample
		wantRules(t, CheckGaps(rec, BoardStats{}, 1, l))
		rec.Cmds[1].T = lastMissing + 50_000 // the window starts exactly at it
		wantRules(t, CheckGaps(rec, BoardStats{}, 1, l), "transient")
	})

	t.Run("a custom step limit", func(t *testing.T) {
		duties := []float64{0.3, 0.31, 0.31}
		rec := gapRec(duties, 20, nil)
		step1 := (rec.Cmds[1].T - rec.Cmds[0].T) / 50_000
		lim := l
		lim.TransientStep = 0.005
		wantRules(t, CheckGaps(gapRec(duties, 20, holeOf(step1+10, 1)), BoardStats{}, 1, lim), "transient")
	})

	// Segment 0 is entered from EntryDuty (1.0): the preflight's hold and the fail-safe level of an idle board
	// (D-18, MEAS-02), so it is a step like any other (F-01, the 07-09 note).
	t.Run("entry hole: segment 0 is a step from duty 1", func(t *testing.T) {
		duties := []float64{0, 0, 0}
		// a 3-sample hole 0.5 s after cmd 0
		v := CheckGaps(gapRec(duties, 20, holeOf(10, 3)), BoardStats{}, 1, l)
		wantRules(t, v, "transient")
		if len(v) != 1 {
			t.Fatalf("%d violations, want 1", len(v))
		}
		if v[0].Seg != 0 {
			t.Errorf("violation names segment %d, want 0", v[0].Seg)
		}
		if !strings.Contains(v[0].Msg, "from duty 1 to 0") {
			t.Errorf("message %q does not name the step from duty 1 to 0", v[0].Msg)
		}
	})

	t.Run("entry near full: a step under the limit is exempt", func(t *testing.T) {
		// |1 - 0.98| = 0.02 < TransientStep
		wantRules(t, CheckGaps(gapRec([]float64{0.98, 0.98, 0.98}, 20, holeOf(10, 3)), BoardStats{}, 1, l))
		// |1 - 0.95| is exactly the limit and counts
		wantRules(t, CheckGaps(gapRec([]float64{0.95, 0.95, 0.95}, 20, holeOf(10, 3)), BoardStats{}, 1, l), "transient")
	})

	t.Run("entry late hole: 3 s after cmd 0 only the fraction and hole rules apply", func(t *testing.T) {
		// the window ends 2 s after cmd 0 (k = 40); k = 60 is 3 s after it
		wantRules(t, CheckGaps(gapRec([]float64{0, 0, 0}, 20, holeOf(60, 3)), BoardStats{}, 1, l))
	})

	t.Run("other port", func(t *testing.T) {
		v := CheckGaps(gapRec(steady, 20, nil), BoardStats{OtherPulses: [4]int64{0, 0, 1, 0}}, 1, l)
		wantRules(t, v, "other_port")
		if !strings.Contains(v[0].Msg, "port 3") || !strings.Contains(v[0].Msg, "1 pulse") {
			t.Errorf("message %q", v[0].Msg)
		}
		// the chosen port's own entry is never a violation
		wantRules(t, CheckGaps(gapRec(steady, 20, nil), BoardStats{OtherPulses: [4]int64{9, 0, 0, 0}}, 1, l))
	})

	t.Run("reset", func(t *testing.T) {
		v := CheckGaps(gapRec(steady, 20, nil), BoardStats{Reset: "device time or sequence number went back"}, 1, l)
		wantRules(t, v, "reset")
	})

	t.Run("sorted by device time", func(t *testing.T) {
		rec := gapRec([]float64{0.3, 0.7, 0.7}, 20, mergeSets(holeOf(450, 30), holeOf(30, 1)))
		v := CheckGaps(rec, BoardStats{}, 1, l)
		for i := 1; i < len(v); i++ {
			if v[i].FromUS < v[i-1].FromUS {
				t.Errorf("violations out of order: %+v", v)
			}
		}
		if len(v) < 2 {
			t.Errorf("expected several violations, got %+v", v)
		}
	})

	t.Run("limits are strict over", func(t *testing.T) {
		tight := GapLimits{MaxFraction: 0.01, MaxHole: 50 * time.Millisecond, TransientStep: 0.05, TransientAfter: 2 * time.Second}
		wantRules(t, CheckGaps(gapRec(steady, 20, holeOf(500, 1)), BoardStats{}, 1, tight))
		wantRules(t, CheckGaps(gapRec(steady, 20, holeOf(500, 2)), BoardStats{}, 1, tight), "hole")
	})
}

func mergeSets(a, b map[int64]bool) map[int64]bool {
	for k := range b {
		a[k] = true
	}
	return a
}

// TestCrossCheck: the stock readings of the chosen port against the count rate over the same tail of a top
// segment (D-16): a reading before the first 5 s of the segment is not used, fewer than 3 readings give no
// difference, and a port the board has no stock sensor for is not read.
func TestCrossCheck(t *testing.T) {
	// One top segment of 20 s from device time 1 s at 1200 rpm of a ppr 2 fan: 40 pulses per second.
	rec := &recording.Recording{Header: recording.Header{SampleMS: 50, Plan: recording.Plan{Name: "x", Segments: []recording.Segment{
		{Role: recording.RoleRest, Duty: 0, DwellS: 1}, {Role: recording.RoleTop, Duty: 1, DwellS: 20}}}},
		Cmds: []recording.Cmd{{K: "cmd", Seg: 0, T: 1_000_000}, {K: "cmd", Seg: 1, T: 2_000_000, Duty: 1}}}
	for k := int64(0); k <= 420; k++ {
		rec.Samples = append(rec.Samples, recording.Sample{K: "s", Seq: k + 1, T: 1_000_000 + k*50_000, N: k * 2})
	}
	stock := func(port int, rpm float32, afterS float64) StockReading {
		return StockReading{Port: port, RPM: rpm, AfterT: int64(afterS * 1e6)}
	}
	stats := BoardStats{Stock: []StockReading{
		stock(1, 5000, 4), // inside the first 5 s of the segment: not used
		stock(1, 1260, 8), stock(1, 1260, 12), stock(1, 1260, 16), stock(1, 1260, 20),
		stock(2, 99, 10), // another port
	}}
	got := CrossCheck(rec, stats, 1, 2)
	if len(got) != 1 || got[0].Seg != 1 || got[0].Readings != 4 {
		t.Fatalf("cross check = %+v", got)
	}
	e := got[0]
	if e.StockRPM == nil || *e.StockRPM != 1260 || e.CountRPM == nil || *e.CountRPM < 1199 || *e.CountRPM > 1201 {
		t.Fatalf("stock %v count %v", e.StockRPM, e.CountRPM)
	}
	if e.DiffPct == nil || *e.DiffPct < 4.9 || *e.DiffPct > 5.1 {
		t.Errorf("diff_pct = %v, want about 5 (1260 against 1200)", e.DiffPct)
	}
	few := CrossCheck(rec, BoardStats{Stock: stats.Stock[:3]}, 1, 2) // two usable readings
	if len(few) != 1 || few[0].Readings != 2 || few[0].DiffPct != nil || few[0].StockRPM != nil {
		t.Errorf("two readings: %+v", few)
	}
	if none := CrossCheck(rec, BoardStats{}, 1, 2); len(none) != 1 || none[0].Readings != 0 || none[0].DiffPct != nil {
		t.Errorf("no readings: %+v", none)
	}
}

// TestNativeBoardCountWentBack: a count that goes back on any port, not only the measured one, is a restart
// of the board (board_unreachable) and shows in the stats as a reset, the input of the reset rule.
func TestNativeBoardCountWentBack(t *testing.T) {
	b := &NativeBoard{m: &Meter{}, o: NativeOptions{Port: 1}, gos: map[int]meterline.Event{}, ends: map[int]meterline.Event{}}
	rec := func(seq uint32, ts int64, n [4]int64) Item {
		return Item{Kind: ItemSamples, Records: []meterline.Record{{Seq: seq, T: ts, Seg: -1, K: 5, N: n}}}
	}
	for _, it := range []Item{rec(1, 100, [4]int64{5, 0, 3, 0}), rec(2, 200, [4]int64{6, 0, 3, 0})} {
		if err := b.absorb(it); err != nil {
			t.Fatalf("absorb: %v", err)
		}
	}
	if b.Stats().Reset != "" {
		t.Fatalf("reset %q before any restart", b.Stats().Reset)
	}
	err := b.absorb(rec(3, 300, [4]int64{7, 0, 2, 0}))
	me := meterError(t, err)
	if me.Code != CodeBoardUnreachable || !strings.Contains(me.Msg, "count of port 3 went back") {
		t.Fatalf("got %+v", me)
	}
	if !strings.Contains(b.Stats().Reset, "port 3") {
		t.Errorf("reset = %q", b.Stats().Reset)
	}
}
