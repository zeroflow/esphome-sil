package model

import (
	"maps"
	"math"
	"slices"
	"testing"
	"time"
)

// tachKinds are the TACH-group rows of FaultKinds, each with its catalog defaults.
func tachKinds() []Fault {
	var out []Fault
	for _, k := range FaultKinds {
		if k.Group == GroupTach {
			out = append(out, Fault{Kind: k.Kind, Params: k.Defaults()})
		}
	}
	return out
}

// settledPlant returns a plant of p stepped under duty for 5 s (a whole number of gates).
func settledPlant(p Params, seed uint64) *Plant {
	pl := NewPlant(p, 1, seed)
	run(pl, 0.5, 5*time.Second, tick)
	return pl
}

// gatesUnder steps pl for n gates under duty in 10 ms ticks and returns the Reading after each one.
func gatesUnder(pl *Plant, duty float64, n int) []float64 {
	var out []float64
	for i := 0; i < n; i++ {
		run(pl, duty, TachGate, tick)
		r, _ := pl.Reading()
		out = append(out, r)
	}
	return out
}

func sum(v []float64) (s float64) {
	for _, x := range v {
		s += x
	}
	return s
}

func TestFaultTachDead(t *testing.T) {
	t.Run("pulse tach", func(t *testing.T) {
		pl := NewPlant(tachFan(1100, 2, 0), 1, 7)
		run(pl, 0.5, 5500*time.Millisecond, tick) // mid-gate
		pl.Frame()                                // drain the pulses counted before the fault
		pl.SetFaults(Faults{kindFault(FaultTachDead)})
		run(pl, 0.5, 50*time.Millisecond, tick)
		if f := pl.Frame(); f != 0 {
			t.Errorf("Frame 50 ms after the set = %v, want 0", f)
		}
		if c := pl.Current(); c != 0 {
			t.Errorf("Current after that Frame = %v, want 0", c)
		}
		run(pl, 0.5, 450*time.Millisecond, tick) // gate 6 ends: it saw both halves
		if r, _ := pl.Reading(); r == 0 || r > 1100 {
			t.Errorf("Reading of the gate the fault was set in = %v, want a partial reading", r)
		}
		run(pl, 0.5, TachGate, tick) // the first gate that starts after the set
		if r, ok := pl.Reading(); !ok || r != 0 {
			t.Errorf("Reading of the first gate after the set = %v (ok %v), want 0", r, ok)
		}
		if math.Abs(pl.Shaft()-1100) > 1e-6 || !pl.Running() {
			t.Errorf("shaft %v running %v, want it to keep spinning at 1100", pl.Shaft(), pl.Running())
		}
		pl.SetFaults(nil)
		run(pl, 0.5, 2*TachGate, tick)
		if r, _ := pl.Reading(); math.Abs(r-1100) > 30 {
			t.Errorf("Reading by the second full gate after the clear = %v, want 1100 within 30", r)
		}
	})
	t.Run("ideal tach", func(t *testing.T) {
		pl := NewPlant(idealFan(1100, 0.05), 1, 7)
		run(pl, 0.5, 5500*time.Millisecond, tick)
		pl.SetFaults(Faults{kindFault(FaultTachDead)})
		if f, c := pl.Frame(), pl.Current(); f != 0 || c != 0 {
			t.Errorf("Frame %v / Current %v right after the set, want 0 at once", f, c)
		}
		run(pl, 0.5, 500*time.Millisecond, tick)
		if r, _ := pl.Reading(); math.Abs(r-550) > 1e-6 {
			t.Errorf("Reading of the gate the fault was set in = %v, want the time-weighted 550", r)
		}
		run(pl, 0.5, TachGate, tick)
		if r, _ := pl.Reading(); r != 0 {
			t.Errorf("Reading of the first full gate after the set = %v, want 0", r)
		}
		if math.Abs(pl.Shaft()-1100) > 1e-6 {
			t.Errorf("shaft %v, want 1100", pl.Shaft())
		}
		pl.SetFaults(nil)
		if f := pl.Frame(); math.Abs(f-1100) > 1e-6 {
			t.Errorf("Frame after the clear = %v, want the shaft 1100", f)
		}
	})
}

func TestFaultWrongPPR(t *testing.T) {
	// Pulse tach: ppr 4 against the board's 2 reads twice the shaft.
	pl := settledPlant(tachFan(1100, 2, 0), 7)
	pl.SetFaults(Faults{kindFault(FaultWrongPPR, "ppr", 4.0)})
	for i, r := range gatesUnder(pl, 0.5, 10) {
		if math.Abs(r-2200) > 30 {
			t.Errorf("gate %d after the set: reading %v, want 2200 within 30", i+1, r)
		}
	}
	if math.Abs(pl.Shaft()-1100) > 1e-6 {
		t.Errorf("shaft %v, want 1100", pl.Shaft())
	}

	// A ppr equal to the fan's own gives the healthy log, gate for gate and frame for frame.
	a, b := NewPlant(tachFan(1100, 2, 40), 1, 7), NewPlant(tachFan(1100, 2, 40), 1, 7)
	b.SetFaults(Faults{kindFault(FaultWrongPPR, "ppr", 2.0)})
	for i := 0; i < 3000; i++ {
		a.Step(0.5, tick)
		b.Step(0.5, tick)
		if i%5 == 4 && a.Frame() != b.Frame() {
			t.Fatalf("tick %d: wrong_ppr 2 frame differs from healthy", i)
		}
		ra, _ := a.Reading()
		rb, _ := b.Reading()
		if ra != rb {
			t.Fatalf("tick %d: wrong_ppr 2 reading %v, healthy %v", i, rb, ra)
		}
	}

	// Ideal tach: the frame and Current are the shaft times ppr/2, exactly.
	id := settledPlant(idealFan(1100, 0.05), 7)
	id.SetFaults(Faults{kindFault(FaultWrongPPR, "ppr", 4.0)})
	for i := 0; i < 200; i++ {
		id.Step(0.5, tick)
		if id.Frame() != 2*id.Shaft() || id.Current() != 2*id.Shaft() {
			t.Fatalf("ideal wrong_ppr 4: Frame %v Current %v Shaft %v, want 2 x Shaft exactly", id.Frame(), id.Current(), id.Shaft())
		}
	}
	if gates := gatesUnder(id, 0.5, 3); math.Abs(gates[2]-2200) > 1e-6 {
		t.Errorf("ideal wrong_ppr 4: reading %v, want 2200", gates[2])
	}
}

// pulses600 returns the kept pulses of a 600 s run: the sum of the gate readings / 30.
func pulses600(pl *Plant, duty float64) float64 { return sum(gatesUnder(pl, duty, 600)) / 30 }

func TestFaultIntermittent(t *testing.T) {
	const total = 600 * time.Second
	build := func(seed uint64, loss float64) *Plant {
		pl := NewPlant(tachFan(1100, 2, 0), 1, seed)
		pl.SetFaults(Faults{kindFault(FaultIntermittent, "loss", loss)})
		return pl
	}

	// The kept fraction of the pulses is 1 - loss.
	healthy := NewPlant(tachFan(1100, 2, 0), 1, 7)
	faulty := build(7, 0.3)
	hp, fp := pulses600(healthy, 0.5), pulses600(faulty, 0.5)
	if ratio := fp / hp; math.Abs(ratio-0.70) > 0.02 {
		t.Errorf("kept pulses / healthy pulses = %v (%v of %v), want 0.70 +- 0.02", ratio, fp, hp)
	}

	// The shaft is a healthy twin's, every tick.
	tw, f2 := NewPlant(tachFan(1100, 2, 0), 1, 7), build(7, 0.3)
	for i := 0; i < 6000; i++ {
		tw.Step(0.5, tick)
		f2.Step(0.5, tick)
		if tw.Shaft() != f2.Shaft() || tw.Running() != f2.Running() {
			t.Fatalf("tick %d: shaft %v running %v, healthy twin %v %v", i, f2.Shaft(), f2.Running(), tw.Shaft(), tw.Running())
		}
	}

	// Tick-timing independent: identical reading logs for every tick pattern.
	ref := runPattern(build(7, 0.3), 0.5, tickPatterns["10ms"], total)
	levels := map[float64]bool{}
	for _, v := range ref {
		levels[v] = true
	}
	if len(ref) != 600 || len(levels) < 3 {
		t.Fatalf("reference run: %d gates, %d levels; the test would prove nothing", len(ref), len(levels))
	}
	for name, pattern := range tickPatterns {
		log := runPattern(build(7, 0.3), 0.5, pattern, total)
		if len(log) == 0 {
			t.Fatalf("%s: no gate completed", name)
		}
		for g, v := range log {
			if v != ref[g] {
				t.Errorf("%s: reading of gate %d = %v, want %v (10 ms pattern)", name, g, v, ref[g])
			}
		}
	}

	// The same seed and port give an identical log, another seed or port a different one.
	again := runPattern(build(7, 0.3), 0.5, tickPatterns["10ms"], total)
	if !maps.Equal(again, ref) {
		t.Error("the same seed and port gave a different reading log")
	}
	other := runPattern(build(8, 0.3), 0.5, tickPatterns["10ms"], total)
	if maps.Equal(other, ref) {
		t.Error("another seed gave the identical reading log")
	}
	p2 := NewPlant(tachFan(1100, 2, 0), 2, 7)
	p2.SetFaults(Faults{kindFault(FaultIntermittent, "loss", 0.3)})
	if maps.Equal(runPattern(p2, 0.5, tickPatterns["10ms"], total), ref) {
		t.Error("another port gave the identical reading log")
	}
}

// A fault switched on later sees the same pulse sequence: the ordinal counts every pulse, so a drop
// decision depends on the pulse, not on when the fault was set.
func TestFaultIntermittentKeyedOnThePulse(t *testing.T) {
	a := NewPlant(tachFan(1100, 2, 0), 1, 7)
	a.SetFaults(Faults{kindFault(FaultIntermittent, "loss", 0.5)})
	b := NewPlant(tachFan(1100, 2, 0), 1, 7)
	run(a, 0.5, 20*time.Second, tick)
	run(b, 0.5, 10*time.Second, tick)
	b.SetFaults(Faults{kindFault(FaultIntermittent, "loss", 0.5)})
	run(b, 0.5, 10*time.Second, tick)
	if a.tach.ordinal != b.tach.ordinal || a.tach.ordinal < 700 {
		t.Fatalf("ordinal %d vs %d, want equal and counted without a fault", a.tach.ordinal, b.tach.ordinal)
	}
	// The same pulses carry the same draws.
	for _, o := range []int64{1, 2, 99, 700} {
		if dropU(7, 1, o) != dropU(7, 1, o) || dropU(7, 1, o) == dropU(7, 2, o) {
			t.Errorf("dropU(7, ·, %d) is not a keyed function of the port", o)
		}
	}
}

func TestFaultIntermittentIdealJitter(t *testing.T) {
	const gates = 600
	build := func(seed uint64, port int) *Plant {
		pl := NewPlant(idealFan(1000, 0.05), port, seed)
		run(pl, 0.5, 5*time.Second, tick)
		pl.SetFaults(Faults{kindFault(FaultIntermittent, "loss", 0.3)})
		return pl
	}
	type trace struct{ readings, frames []float64 }
	record := func(pl *Plant, twin *Plant) (trace, trace) {
		var tr, tt trace
		for g := 0; g < gates; g++ {
			for i := 0; i < 100; i++ {
				pl.Step(0.5, tick)
				tr.frames = append(tr.frames, pl.Frame())
				if twin != nil {
					twin.Step(0.5, tick)
					tt.frames = append(tt.frames, twin.Frame())
					if pl.Current() > twin.Current() {
						t.Fatalf("gate %d tick %d: Current %v above the twin's %v", g, i, pl.Current(), twin.Current())
					}
					if pl.Shaft() != twin.Shaft() || pl.Running() != twin.Running() {
						t.Fatalf("gate %d tick %d: shaft differs from the twin", g, i)
					}
				}
			}
			r, _ := pl.Reading()
			tr.readings = append(tr.readings, r)
			if twin != nil {
				tr2, _ := twin.Reading()
				tt.readings = append(tt.readings, tr2)
			}
		}
		return tr, tt
	}
	twin := NewPlant(idealFan(1000, 0.05), 1, 7)
	run(twin, 0.5, 5*time.Second, tick)
	a, tw := record(build(7, 1), twin)

	// Reproducible per seed, different for another seed.
	a2, _ := record(build(7, 1), nil)
	if !slices.Equal(a.readings, a2.readings) || !slices.Equal(a.frames, a2.frames) {
		t.Error("the same seed and port gave a different reading or frame log")
	}
	b, _ := record(build(9, 1), nil)
	if slices.Equal(a.readings, b.readings) {
		t.Error("another seed gave the identical reading log")
	}

	// Jitter: many distinct values, a real spread, the mean near 1 - loss.
	distinct := map[float64]bool{}
	lo, hi := math.Inf(1), math.Inf(-1)
	ratioSum := 0.0
	for i, r := range a.readings {
		distinct[r] = true
		lo, hi = min(lo, r), max(hi, r)
		ratioSum += r / tw.readings[i]
		if r > tw.readings[i]*(1+1e-9) {
			t.Fatalf("gate %d: reading %v above the twin's %v", i+1, r, tw.readings[i])
		}
	}
	if len(distinct) <= 100 {
		t.Errorf("%d distinct gate readings, want more than 100", len(distinct))
	}
	if hi-lo < 0.3*tw.readings[0] {
		t.Errorf("spread of the readings %v, want at least 0.3 x %v", hi-lo, tw.readings[0])
	}
	if mean := ratioSum / gates; math.Abs(mean-0.70) > 0.02 {
		t.Errorf("mean kept fraction %v, want 0.70 +- 0.02", mean)
	}
	for i, f := range a.frames {
		if f > tw.frames[i] {
			t.Fatalf("tick %d: Frame %v above the twin's %v", i, f, tw.frames[i])
		}
	}

	// Tick timing does not matter: the gate readings agree for every tick pattern.
	refPlant := build(7, 1)
	ref := runPattern(refPlant, 0.5, tickPatterns["10ms"], 30*time.Second)
	for name, pattern := range tickPatterns {
		log := runPattern(build(7, 1), 0.5, pattern, 30*time.Second)
		if len(log) == 0 {
			t.Fatalf("%s: no gate completed", name)
		}
		for g, v := range log {
			if relDiff(v, ref[g]) > 1e-9 {
				t.Errorf("%s: reading of gate %d = %v, want %v", name, g, v, ref[g])
			}
		}
	}
}

func TestFaultIntermittentBounds(t *testing.T) {
	kind, _ := FaultKindOf(FaultIntermittent)
	loss, _ := kind.Param("loss")
	cases := []struct{ loss, kept, tol float64 }{
		{loss.Min, 1 - loss.Min, 0.005},
		{loss.Max, 1 - loss.Max, 0.01},
	}
	for _, tc := range cases {
		fault := Faults{kindFault(FaultIntermittent, "loss", tc.loss)}

		// Pulse tach: the kept fraction matches 1 - loss, gates are finite and never negative.
		healthy := NewPlant(tachFan(1100, 2, 0), 1, 7)
		faulty := NewPlant(tachFan(1100, 2, 0), 1, 7)
		faulty.SetFaults(fault)
		var hp, fp float64
		for g := 0; g < 600; g++ {
			for i := 0; i < 100; i++ {
				healthy.Step(0.5, tick)
				faulty.Step(0.5, tick)
				if healthy.Shaft() != faulty.Shaft() {
					t.Fatalf("loss %v: shaft differs from the twin", tc.loss)
				}
			}
			hr, _ := healthy.Reading()
			fr, _ := faulty.Reading()
			if math.IsNaN(fr) || math.IsInf(fr, 0) || fr < 0 {
				t.Fatalf("loss %v gate %d: reading %v, want finite and >= 0", tc.loss, g+1, fr)
			}
			hp += hr / 30
			fp += fr / 30
		}
		if ratio := fp / hp; math.Abs(ratio-tc.kept) > tc.tol {
			t.Errorf("loss %v: kept / healthy pulses = %v, want %v +- %v", tc.loss, ratio, tc.kept, tc.tol)
		}

		// Ideal tach: finite, >= 0, never above the twin, mean kept fraction matches.
		ih, ip := NewPlant(idealFan(1000, 0.05), 1, 7), NewPlant(idealFan(1000, 0.05), 1, 7)
		run(ih, 0.5, 5*time.Second, tick)
		run(ip, 0.5, 5*time.Second, tick)
		ip.SetFaults(fault)
		ratios := 0.0
		for g := 0; g < 600; g++ {
			for i := 0; i < 100; i++ {
				ih.Step(0.5, tick)
				ip.Step(0.5, tick)
				if f := ip.Frame(); f > ip.Shaft() || f < 0 || math.IsNaN(f) {
					t.Fatalf("loss %v: ideal Frame %v, want within 0..Shaft %v", tc.loss, f, ip.Shaft())
				}
			}
			hr, _ := ih.Reading()
			ir, _ := ip.Reading()
			if math.IsNaN(ir) || math.IsInf(ir, 0) || ir < 0 || ir > hr*(1+1e-9) {
				t.Fatalf("loss %v gate %d: ideal reading %v, twin %v", tc.loss, g+1, ir, hr)
			}
			ratios += ir / hr
		}
		if mean := ratios / 600; math.Abs(mean-tc.kept) > tc.tol {
			t.Errorf("loss %v: ideal mean kept fraction %v, want %v +- %v", tc.loss, mean, tc.kept, tc.tol)
		}
	}
	// keptFraction itself stays in [0, 1] for every draw at both bounds.
	for _, tc := range cases {
		for _, u := range []float64{0, 0.25, 0.5, 0.999999, math.Nextafter(1, 0)} {
			if k := keptFraction(tc.loss, u); k < 0 || k > 1 || math.IsNaN(k) {
				t.Errorf("keptFraction(%v, %v) = %v", tc.loss, u, k)
			}
		}
	}
}

func TestFaultTachShaftTwin(t *testing.T) {
	fans := map[string]Params{
		"pulse": func() Params { p := ssTach(); p.Tach.NoiseRPM = 25; return p }(),
		"ideal": func() Params { p := ssFan; p.Datasheet = testDatasheet(); return p }(),
	}
	for name, p := range fans {
		for _, f := range tachKinds() {
			a, b := NewPlant(p, 3, 11), NewPlant(p, 3, 11)
			b.SetFaults(Faults{f})
			for i := 0; i < 12000; i++ {
				duty := []float64{0.02, 0.5, 1.0, 0.04, 0.3, 0.8}[(i/1000)%6]
				a.Step(duty, tick)
				b.Step(duty, tick)
				a1, w1, ok1 := a.Outputs()
				a2, w2, ok2 := b.Outputs()
				if a.Shaft() != b.Shaft() || a.Running() != b.Running() || a.State() != b.State() || a1 != a2 || w1 != w2 || ok1 != ok2 {
					t.Fatalf("%s %s: tick %d: %+v %v %v vs healthy %+v %v %v", name, f.Kind, i, b.State(), a2, w2, a.State(), a1, w1)
				}
			}
		}
	}
}

func TestFaultTachReadersAgree(t *testing.T) {
	for name, p := range map[string]Params{"pulse": tachFan(1100, 2, 0), "ideal": idealFan(1100, 0.05)} {
		for _, f := range tachKinds() {
			pl := settledPlant(p, 5)
			pl.Frame()
			pl.SetFaults(Faults{f})
			var frames, readings []float64
			for i := 0; i < 2000; i++ {
				pl.Step(0.5, tick)
				if i%5 == 4 {
					frames = append(frames, pl.Frame())
					if c := pl.Current(); c != frames[len(frames)-1] {
						t.Fatalf("%s %s: Current %v, want the last Frame %v", name, f.Kind, c, frames[len(frames)-1])
					}
				}
				if i%100 == 99 {
					r, _ := pl.Reading()
					readings = append(readings, r)
				}
			}
			fm, rm := sum(frames)/float64(len(frames)), sum(readings)/float64(len(readings))
			if math.Abs(fm-rm) > 0.01*math.Max(fm, rm)+1e-9 {
				t.Errorf("%s %s: mean Frame %v vs mean Reading %v over 20 s, want within 1 %%", name, f.Kind, fm, rm)
			}
		}
	}
}

func TestFaultTachMidGate(t *testing.T) {
	// Set in the middle of a gate: the reading is the time-weighted mean of 1000 and 2000.
	pl := NewPlant(idealFan(1000, 0.05), 1, 7)
	run(pl, 0.5, 5500*time.Millisecond, tick)
	pl.SetFaults(Faults{kindFault(FaultWrongPPR, "ppr", 4.0)})
	run(pl, 0.5, 500*time.Millisecond, tick)
	if r, ok := pl.Reading(); !ok || relDiff(r, 1500) > 1e-9 {
		t.Errorf("mid-gate set: reading %v (ok %v), want 1500", r, ok)
	}
	// Set exactly on a gate edge: the next gate reads the full 2000.
	pl = NewPlant(idealFan(1000, 0.05), 1, 7)
	run(pl, 0.5, 5*time.Second, tick)
	pl.SetFaults(Faults{kindFault(FaultWrongPPR, "ppr", 4.0)})
	run(pl, 0.5, TachGate, tick)
	if r, _ := pl.Reading(); relDiff(r, 2000) > 1e-9 {
		t.Errorf("edge set: reading %v, want 2000", r)
	}
	// The same on a step that spans a gate edge, for every tick pattern.
	for name, pattern := range tickPatterns {
		p := NewPlant(idealFan(1000, 0.05), 1, 7)
		run(p, 0.5, 5500*time.Millisecond, tick)
		p.SetFaults(Faults{kindFault(FaultWrongPPR, "ppr", 4.0)})
		log := runPattern(p, 0.5, pattern, 3*time.Second)
		for g, v := range log {
			if g == 6 && relDiff(v, 1500) > 1e-9 {
				t.Errorf("%s: mid-gate reading of gate 6 = %v, want 1500", name, v)
			}
			if g >= 7 && relDiff(v, 2000) > 1e-9 {
				t.Errorf("%s: reading of gate %d = %v, want 2000", name, g, v)
			}
		}
	}
}
