package model

import (
	"math"
	"reflect"
	"testing"
	"time"
)

// kindFault is the fault of kind with its catalog defaults, overridden by kv (name, value pairs).
func kindFault(kind string, kv ...any) Fault {
	k, ok := FaultKindOf(kind)
	if !ok {
		panic("unknown fault kind " + kind)
	}
	f := Fault{Kind: kind, Params: k.Defaults()}
	for i := 0; i < len(kv); i += 2 {
		f.Params[kv[i].(string)] = kv[i+1].(float64)
	}
	return f
}

// testDatasheet is a datasheet whose ref_rpm is the top of ssFan.
func testDatasheet() *Datasheet { return &Datasheet{AirflowM3h: 100, PowerW: 2.5, RefRPM: 1700} }

// ssTach is ssFan with a pulse tach (ppr 2, no noise) and a datasheet.
func ssTach() Params {
	p := ssFan
	p.Tach = TachParams{PPR: 2}
	p.Datasheet = testDatasheet()
	return p
}

// ticksTo returns how many ticks of duty it takes for the shaft to reach rpm >= want (at most max).
func ticksTo(pl *Plant, duty, want float64, max int) int {
	for i := 1; i <= max; i++ {
		pl.Step(duty, tick)
		if pl.Shaft() >= want {
			return i
		}
	}
	return max + 1
}

func TestFaultFrozenHoldsShaft(t *testing.T) {
	pl := NewPlant(ssFan, 1, 7)
	run(pl, 0.8, 5*time.Second, tick)
	r := pl.Shaft()
	if r < 1500 || !pl.Running() {
		t.Fatalf("setup: shaft %v running %v, want a running fan", r, pl.Running())
	}
	pl.SetFaults(Faults{kindFault(FaultFrozen)})
	if pl.Shaft() != r || !pl.Running() {
		t.Fatalf("after SetFaults(frozen): shaft %v running %v, want %v and true", pl.Shaft(), pl.Running(), r)
	}
	for _, duty := range []float64{0.1, 1.0, 0, 0.5} {
		for i := 0; i < 3000; i++ {
			pl.Step(duty, tick)
			if pl.Shaft() != r || !pl.Running() {
				t.Fatalf("frozen at duty %v, tick %d: shaft %v running %v, want %v and true", duty, i, pl.Shaft(), pl.Running(), r)
			}
		}
	}

	// The tach keeps counting the held speed.
	tp := NewPlant(tachFan(1100, 2, 0), 1, 7)
	run(tp, 0.5, 5*time.Second, tick)
	tp.SetFaults(Faults{kindFault(FaultFrozen)})
	for _, duty := range []float64{0.1, 1.0} {
		for i := 0; i < 3000; i++ {
			tp.Step(duty, tick)
			if rd, ok := tp.Reading(); !ok || math.Abs(rd-1100) > 30 {
				t.Fatalf("tach under frozen, duty %v tick %d: reading %v (ok %v), want within 30 of 1100", duty, i, rd, ok)
			}
		}
	}

	// Clearing at duty 0.2 resumes the normal dynamics from the held rpm: 63 % of the gap to the
	// 0.2 target (600) is closed after TauDown (0.8 s), the healthy time constant.
	pl.SetFaults(nil)
	run(pl, 0.2, 800*time.Millisecond, tick)
	want := r + (600-r)*(1-math.Exp(-1))
	if relDiff(pl.Shaft(), want) > 1e-9 {
		t.Errorf("0.8 s after the clear at duty 0.2: shaft %v, want %v (63 %% of the gap closed)", pl.Shaft(), want)
	}
}

func TestFaultFrozenDuringCoastAndStartDelay(t *testing.T) {
	t.Run("coast", func(t *testing.T) {
		pl := NewPlant(ssFan, 1, 7)
		run(pl, 0.8, 5*time.Second, tick)
		run(pl, 0, time.Second, tick)
		r := pl.Shaft()
		if pl.Running() || r <= 0 || r >= 1500 {
			t.Fatalf("setup: running %v shaft %v, want a coasting fan with a falling rpm", pl.Running(), r)
		}
		pl.SetFaults(Faults{kindFault(FaultFrozen)})
		if pl.Shaft() != r || pl.Running() {
			t.Fatalf("after SetFaults(frozen): shaft %v running %v, want %v and false", pl.Shaft(), pl.Running(), r)
		}
		for _, duty := range []float64{0, 1.0} {
			for i := 0; i < 3000; i++ {
				pl.Step(duty, tick)
				if pl.Shaft() != r || pl.Running() {
					t.Fatalf("frozen coast at duty %v, tick %d: shaft %v running %v, want %v and false", duty, i, pl.Shaft(), pl.Running(), r)
				}
			}
		}
		// Clearing at duty 0 resumes the coast from r: 63 % gone after CoastTau (3 s).
		pl.SetFaults(nil)
		run(pl, 0, 3*time.Second, tick)
		if want := r * math.Exp(-1); relDiff(pl.Shaft(), want) > 1e-9 || pl.Running() {
			t.Errorf("3 s after the clear: shaft %v running %v, want %v and false", pl.Shaft(), pl.Running(), want)
		}
	})

	t.Run("coast on a tach fan", func(t *testing.T) {
		p := tachFan(1100, 2, 0)
		p.CoastTau = 3
		pl := NewPlant(p, 1, 7)
		run(pl, 0.5, 5*time.Second, tick) // ends on a gate edge
		run(pl, 0, time.Second, tick)     // coasts to 1100 e^-1/3, ends on a gate edge
		r := pl.Shaft()
		if pl.Running() || r < 700 {
			t.Fatalf("setup: running %v shaft %v, want a coasting fan", pl.Running(), r)
		}
		pl.SetFaults(Faults{kindFault(FaultFrozen)})
		for i := 0; i < 3000; i++ {
			pl.Step(0, tick)
			if pl.Shaft() != r || pl.Running() {
				t.Fatalf("tick %d: shaft %v running %v, want %v and false", i, pl.Shaft(), pl.Running(), r)
			}
			// Reading is the last completed gate: from the first gate edge after the set it is a gate
			// of the held speed only.
			if rd, ok := pl.Reading(); i >= 99 && (!ok || math.Abs(rd-r) > 30) {
				t.Fatalf("tick %d: reading %v (ok %v), want within 30 of %v", i, rd, ok, r)
			}
		}
		pl.SetFaults(nil)
		run(pl, 0, 3*time.Second, tick)
		if want := r * math.Exp(-1); relDiff(pl.Shaft(), want) > 1e-9 {
			t.Errorf("3 s after the clear: shaft %v, want %v", pl.Shaft(), want)
		}
	})

	t.Run("start delay", func(t *testing.T) {
		pl := NewPlant(ssFan, 1, 7)
		run(pl, 1.0, ssFan.StartDelay/2, tick)
		if pl.Shaft() != 0 || pl.Running() || pl.State().StartElapsed != ssFan.StartDelay/2 {
			t.Fatalf("setup: %+v, want a pending start with half the delay elapsed", pl.State())
		}
		pl.SetFaults(Faults{kindFault(FaultFrozen)})
		for i := 0; i < 3000; i++ {
			pl.Step(1.0, tick)
			if pl.Shaft() != 0 || pl.Running() || pl.State().StartElapsed != ssFan.StartDelay/2 {
				t.Fatalf("tick %d: %+v, want the pending start untouched", i, pl.State())
			}
		}
		// The pending start resumes with the remaining half of the delay.
		pl.SetFaults(nil)
		run(pl, 1.0, ssFan.StartDelay/2-tick, tick)
		if pl.Shaft() != 0 {
			t.Fatalf("just before the remaining delay ends: shaft %v, want 0", pl.Shaft())
		}
		run(pl, 1.0, 3*tick, tick)
		if pl.Shaft() <= 0 || !pl.Running() {
			t.Errorf("after the remaining delay: shaft %v running %v, want rising", pl.Shaft(), pl.Running())
		}
	})
}

func TestFaultNoStart(t *testing.T) {
	// A fan at rest never starts.
	pl := NewPlant(ssFan, 1, 7)
	pl.SetFaults(Faults{kindFault(FaultNoStart)})
	run(pl, 1.0, 60*time.Second, tick)
	if pl.Shaft() != 0 || pl.Running() {
		t.Fatalf("no_start at rest, 60 s at duty 1: shaft %v running %v, want 0 and false", pl.Shaft(), pl.Running())
	}

	// A running fan keeps running; the fault applies from the next standstill.
	pl = NewPlant(ssFan, 1, 7)
	run(pl, 0.8, 5*time.Second, tick)
	pl.SetFaults(Faults{kindFault(FaultNoStart)})
	run(pl, 0.8, 10*time.Second, tick)
	if !pl.Running() || pl.Shaft() < 1500 {
		t.Fatalf("running fan with no_start: shaft %v running %v, want it to keep running", pl.Shaft(), pl.Running())
	}
	pl.Step(0.04, tick) // below MinDuty: stops at once
	if pl.Running() {
		t.Fatalf("duty 0.04: running, want stopped")
	}
	run(pl, 1.0, 60*time.Second, tick)
	if pl.Shaft() != 0 || pl.Running() {
		t.Fatalf("after the stop, 60 s at duty 1: shaft %v running %v, want 0 and false", pl.Shaft(), pl.Running())
	}
	// Clearing at duty 1.0 starts it after the StartDelay (400 ms).
	pl.SetFaults(nil)
	run(pl, 1.0, 390*time.Millisecond, tick)
	if pl.Running() || pl.Shaft() != 0 {
		t.Fatalf("390 ms after the clear: shaft %v running %v, want still stopped", pl.Shaft(), pl.Running())
	}
	run(pl, 1.0, 2*tick, tick)
	if !pl.Running() {
		t.Fatalf("after the start delay: running false, want started")
	}

	// A "hold" fan never reaches standstill, so no_start leaves it alone.
	hold := ssFan
	hold.BelowMin = "hold"
	hp, twin := NewPlant(hold, 1, 7), NewPlant(hold, 1, 7)
	hp.SetFaults(Faults{kindFault(FaultNoStart)})
	for i := 0; i < 3000; i++ {
		hp.Step(0, tick)
		twin.Step(0, tick)
		if hp.State() != twin.State() {
			t.Fatalf("tick %d: hold fan with no_start %+v, healthy twin %+v", i, hp.State(), twin.State())
		}
	}
	if !hp.Running() || math.Abs(hp.Shaft()-300) > 0.01 {
		t.Errorf("hold fan at duty 0: shaft %v running %v, want its 300 rpm floor", hp.Shaft(), hp.Running())
	}
}

func TestFaultLateStart(t *testing.T) {
	startDuty := ssFan.StartDuty + 0.15 // the effective start duty with late_start{start_duty 0.15}
	late := Faults{kindFault(FaultLateStart, "start_duty", 0.15, "delay_s", 3.0)}

	pl := NewPlant(ssFan, 1, 7)
	pl.SetFaults(late)
	// One step below the effective start duty never starts it.
	run(pl, math.Nextafter(startDuty, 0), 30*time.Second, tick)
	if pl.Shaft() != 0 || pl.Running() {
		t.Fatalf("30 s one step below the effective start duty: shaft %v running %v, want stopped", pl.Shaft(), pl.Running())
	}
	// Exactly at it starts it, after StartDelay + delay_s = 3.4 s (adjacency, FAULT-03).
	run(pl, startDuty, 3390*time.Millisecond, tick)
	if pl.Shaft() != 0 || pl.Running() {
		t.Fatalf("3.39 s at the effective start duty: shaft %v running %v, want still at rest", pl.Shaft(), pl.Running())
	}
	run(pl, startDuty, 3*tick, tick)
	if !pl.Running() || pl.Shaft() <= 0 {
		t.Fatalf("3.42 s at the effective start duty: shaft %v running %v, want started and rising", pl.Shaft(), pl.Running())
	}

	// A running fan keeps running below the effective start duty.
	pl = NewPlant(ssFan, 1, 7)
	run(pl, 0.5, 5*time.Second, tick)
	pl.SetFaults(late)
	run(pl, 0.15, 10*time.Second, tick)
	if !pl.Running() || pl.Shaft() < 450 {
		t.Fatalf("running fan with late_start at duty 0.15: shaft %v running %v, want running", pl.Shaft(), pl.Running())
	}

	// The effective start duty is clamped at 1: 0.5 + 0.9 starts at duty 1.0, not never.
	p := ssFan
	p.StartDuty = 0.5
	pl = NewPlant(p, 1, 7)
	pl.SetFaults(Faults{kindFault(FaultLateStart, "start_duty", 0.9, "delay_s", 0.0)})
	run(pl, 0.99, 10*time.Second, tick)
	if pl.Running() {
		t.Fatalf("duty 0.99 with the effective start duty clamped at 1: running, want stopped")
	}
	run(pl, 1.0, time.Second, tick)
	if !pl.Running() || pl.Shaft() <= 0 {
		t.Fatalf("duty 1.0 with the clamped start duty: shaft %v running %v, want started", pl.Shaft(), pl.Running())
	}

	// Empty input: late_start{0, 0} is the healthy fan, state for state.
	a, b := NewPlant(ssFan, 1, 7), NewPlant(ssFan, 1, 7)
	b.SetFaults(Faults{kindFault(FaultLateStart, "start_duty", 0.0, "delay_s", 0.0)})
	for i := 0; i < 3000; i++ {
		duty := []float64{0.02, 0.12, 0.5, 0.04, 1.0, 0.3}[(i/500)%6]
		a.Step(duty, tick)
		b.Step(duty, tick)
		if a.State() != b.State() {
			t.Fatalf("tick %d: late_start{0,0} %+v, healthy %+v", i, b.State(), a.State())
		}
	}
	// A late_start without params takes the catalog defaults: 0.1 + 0.15 and 0.4 s + 3 s.
	d := NewPlant(ssFan, 1, 7)
	d.SetFaults(Faults{kindFault(FaultLateStart)})
	run(d, 0.24, 30*time.Second, tick)
	if d.Running() {
		t.Errorf("late_start defaults at duty 0.24: running, want stopped")
	}
}

func TestFaultDegraded(t *testing.T) {
	deg := Faults{kindFault(FaultDegraded, "max_rpm", 0.7, "tau", 2.0)}

	// A curve fan settles at max_rpm x the healthy curve.
	pl := NewPlant(ssFan, 1, 7)
	pl.SetFaults(deg)
	run(pl, 1.0, 40*time.Second, tick)
	if want := 0.7 * ssFan.Curve.Up.At(1); math.Abs(pl.Shaft()-want) > 0.01 {
		t.Errorf("degraded settle at duty 1: %v, want %v", pl.Shaft(), want)
	}

	// From a running step the time to 63 % of a duty step doubles (TauUp x 2).
	timeTo63 := func(faults Faults) int {
		p := NewPlant(ssFan, 1, 7)
		p.SetFaults(faults)
		run(p, 0.4, 30*time.Second, tick)
		r0 := p.Shaft()
		return ticksTo(p, 1.0, r0+0.632*(p.eff.Curve.Up.At(1)-r0), 1000)
	}
	healthy, slow := timeTo63(nil), timeTo63(deg)
	if d := slow - 2*healthy; healthy < 40 || d < -1 || d > 1 {
		t.Errorf("time to 63 %% of a duty step: healthy %d ticks, degraded %d ticks, want twice as many (within one tick)", healthy, slow)
	}

	// A schema 1 fan (no Curve) settles at 0.7 x its linear target.
	l := legacySchema1()
	lp := NewPlant(l, 1, 7)
	lp.SetFaults(deg)
	run(lp, 0.5, 60*time.Second, tick)
	if want := 0.7 * linear(l, 0.5); relDiff(lp.Shaft(), want) > 1e-9 {
		t.Errorf("schema 1 degraded at duty 0.5: %v, want %v", lp.Shaft(), want)
	}
	// With CoastTau 0 a stop coasts with the healthy TauDown (0.8 s), not the stretched one.
	r := lp.Shaft()
	run(lp, 0, 800*time.Millisecond, tick)
	if want := r * math.Exp(-1); relDiff(lp.Shaft(), want) > 1e-9 || lp.Running() {
		t.Errorf("degraded coast after 0.8 s: shaft %v running %v, want %v and stopped (healthy TauDown)", lp.Shaft(), lp.Running(), want)
	}
	// With a CoastTau of its own the coast keeps that value.
	cp := NewPlant(ssFan, 1, 7)
	cp.SetFaults(deg)
	run(cp, 0.8, 30*time.Second, tick)
	r = cp.Shaft()
	run(cp, 0, 3*time.Second, tick)
	if want := r * math.Exp(-1); relDiff(cp.Shaft(), want) > 1e-9 {
		t.Errorf("degraded coast after CoastTau: shaft %v, want %v", cp.Shaft(), want)
	}

	// Clearing relaxes to the healthy curve with the healthy TauUp.
	pl.SetFaults(nil)
	r = pl.Shaft()
	run(pl, 1.0, 500*time.Millisecond, tick)
	if want := r + (1700-r)*(1-math.Exp(-1)); relDiff(pl.Shaft(), want) > 1e-9 {
		t.Errorf("0.5 s after the clear: shaft %v, want %v (healthy TauUp)", pl.Shaft(), want)
	}
	run(pl, 1.0, 30*time.Second, tick)
	if math.Abs(pl.Shaft()-1700) > 0.01 {
		t.Errorf("settled after the clear: %v, want 1700", pl.Shaft())
	}

	// FAULT-06: the effective params are plain arithmetic on the loaded ones, no rounding.
	base := ssFan
	base.Curve.Down = Curve{{0.05, 250}, {0.5, 900}, {1, 1650}}
	before := base.Clone()
	e := effectiveParams(base, deg)
	for i, pt := range base.Curve.Up {
		if e.Curve.Up[i].RPM != pt.RPM*0.7 || e.Curve.Up[i].Duty != pt.Duty {
			t.Errorf("up point %d = %+v, want rpm %v exactly", i, e.Curve.Up[i], pt.RPM*0.7)
		}
	}
	for i, pt := range base.Curve.Down {
		if e.Curve.Down[i].RPM != pt.RPM*0.7 {
			t.Errorf("down point %d = %+v, want rpm %v exactly", i, e.Curve.Down[i], pt.RPM*0.7)
		}
	}
	if e.MaxRPM != base.MaxRPM*0.7 || e.MinRPM != base.MinRPM*0.7 || e.TauUp != base.TauUp*2 || e.TauDown != base.TauDown*2 || e.CoastTau != base.CoastTau {
		t.Errorf("scalar params %+v, want max/min x0.7, taus x2, CoastTau kept", e)
	}
	if !reflect.DeepEqual(base, before) {
		t.Error("effectiveParams edited the loaded params")
	}
}

func TestFaultUnplugged(t *testing.T) {
	unplugged := Faults{kindFault(FaultUnplugged)}

	for name, p := range map[string]Params{"stop": ssTach(), "hold": func() Params { h := ssTach(); h.BelowMin = "hold"; return h }()} {
		pl := NewPlant(p, 1, 7)
		run(pl, 0.8, 5*time.Second, tick)
		pl.Frame()
		pl.SetFaults(unplugged)
		if pl.Shaft() != 0 || pl.Running() {
			t.Fatalf("%s: after SetFaults(unplugged): shaft %v running %v, want 0 and false at once", name, pl.Shaft(), pl.Running())
		}
		if a, w, ok := pl.Outputs(); a != 0 || w != 0 || !ok {
			t.Errorf("%s: Outputs = %v %v %v, want 0 0 true (numbers, not null)", name, a, w, ok)
		}
		run(pl, 1.0, 10*time.Second, tick)
		if pl.Shaft() != 0 || pl.Running() {
			t.Errorf("%s: unplugged at duty 1: shaft %v running %v", name, pl.Shaft(), pl.Running())
		}
		if f := pl.Frame(); f != 0 {
			t.Errorf("%s: Frame %v while unplugged, want 0", name, f)
		}
	}

	// Without datasheet values the outputs stay null.
	nd := NewPlant(ssFan, 1, 7)
	nd.SetFaults(unplugged)
	if a, w, ok := nd.Outputs(); a != 0 || w != 0 || ok {
		t.Errorf("no datasheet: Outputs = %v %v %v, want 0 0 false", a, w, ok)
	}

	// Another MECH fault set while unplugged leaves unplugged in force; the other fault applies after
	// the replug (D-05): degraded settles at its target, from rest through the start logic.
	pl := NewPlant(ssTach(), 1, 7)
	run(pl, 1.0, 5*time.Second, tick)
	pl.SetFaults(unplugged)
	pl.SetFaults(Faults{unplugged[0], kindFault(FaultFrozen)})
	run(pl, 1.0, 10*time.Second, tick)
	if pl.Shaft() != 0 || pl.Running() || len(pl.Faults()) != 2 {
		t.Fatalf("unplugged + frozen: shaft %v running %v faults %v, want rest and both recorded", pl.Shaft(), pl.Running(), pl.Faults())
	}
	pl.SetFaults(Faults{unplugged[0], kindFault(FaultDegraded, "max_rpm", 0.7, "tau", 2.0)})
	run(pl, 1.0, 10*time.Second, tick)
	if pl.Shaft() != 0 {
		t.Fatalf("unplugged + degraded: shaft %v, want 0", pl.Shaft())
	}
	pl.SetFaults(Faults{kindFault(FaultDegraded, "max_rpm", 0.7, "tau", 2.0)}) // replug at duty 1.0
	run(pl, 1.0, 390*time.Millisecond, tick)
	if pl.Shaft() != 0 || pl.Running() {
		t.Fatalf("390 ms after the replug: shaft %v running %v, want still at rest (start delay)", pl.Shaft(), pl.Running())
	}
	run(pl, 1.0, 40*time.Second, tick)
	if want := 0.7 * 1700; math.Abs(pl.Shaft()-want) > 0.01 {
		t.Errorf("after the replug under degraded: shaft %v, want %v", pl.Shaft(), want)
	}
}

func TestFaultUnpluggedDuringStartDelay(t *testing.T) {
	pl := NewPlant(ssFan, 1, 7)
	run(pl, 1.0, ssFan.StartDelay/2, tick)
	if pl.State().StartElapsed != ssFan.StartDelay/2 || pl.Running() {
		t.Fatalf("setup: %+v, want a pending start", pl.State())
	}
	pl.SetFaults(Faults{kindFault(FaultUnplugged)})
	if s := pl.State(); pl.Shaft() != 0 || pl.Running() || s.StartElapsed != 0 {
		t.Fatalf("after the unplug: %+v, want rest with no start pending", s)
	}
	for i := 0; i < 3000; i++ {
		pl.Step(1.0, tick)
		if pl.Shaft() != 0 || pl.Running() || pl.State().StartElapsed != 0 {
			t.Fatalf("tick %d unplugged: %+v, want rest", i, pl.State())
		}
	}
	// The replug waits the full start delay again, not the remaining half.
	pl.SetFaults(nil)
	run(pl, 1.0, ssFan.StartDelay-tick, tick)
	if pl.Shaft() != 0 || pl.Running() {
		t.Fatalf("just before the full delay after the replug: %+v, want still at rest", pl.State())
	}
	run(pl, 1.0, 3*tick, tick)
	if pl.Shaft() <= 0 || !pl.Running() {
		t.Errorf("after the full delay: shaft %v running %v, want rising", pl.Shaft(), pl.Running())
	}
}

// TestFaultUnpluggedThenFrozen pins D-07 as amended by the maintainer 2026-11-12 ("Hold at 0 after
// replug"): a replug while frozen is still active holds the rest state at 0 rpm until frozen is cleared,
// never the rpm frozen held before the unplug.
func TestFaultUnpluggedThenFrozen(t *testing.T) {
	frozen := Faults{kindFault(FaultFrozen)}
	both := Faults{kindFault(FaultFrozen), kindFault(FaultUnplugged)}

	for _, name := range []string{"stop", "hold"} {
		t.Run(name, func(t *testing.T) {
			p := ssTach()
			if name == "hold" {
				p.BelowMin = "hold"
			}
			pl := NewPlant(p, 1, 7)
			run(pl, 0.8, 5*time.Second, tick) // ends on a gate edge
			r := pl.Shaft()
			if r < 1500 || !pl.Running() {
				t.Fatalf("setup: shaft %v running %v, want a running fan", r, pl.Running())
			}
			pl.Frame() // drain the pulses counted before the faults
			pl.SetFaults(frozen)
			if pl.Shaft() != r {
				t.Fatalf("frozen: shaft %v, want %v", pl.Shaft(), r)
			}
			pl.SetFaults(both)
			if pl.Shaft() != 0 || pl.Running() {
				t.Fatalf("frozen + unplugged: shaft %v running %v, want 0 and false at once", pl.Shaft(), pl.Running())
			}
			pl.SetFaults(frozen) // the replug, frozen still active
			rest := Initial(p)
			if name == "stop" {
				rest = restState(rest)
			}
			for i := 0; i < 3000; i++ {
				pl.Step(1.0, tick)
				if pl.Shaft() != 0 || pl.State().StartElapsed != 0 || pl.Running() != rest.Running {
					t.Fatalf("tick %d: %+v, want the rest state held at 0 rpm", i, pl.State())
				}
				if f := pl.Frame(); f != 0 {
					t.Fatalf("tick %d: Frame %v, want 0", i, f)
				}
				if rd, ok := pl.Reading(); i >= 99 && ok && rd != 0 {
					t.Fatalf("tick %d: Reading %v, want 0", i, rd)
				}
				if a, w, ok := pl.Outputs(); a != 0 || w != 0 || !ok {
					t.Fatalf("tick %d: Outputs %v %v %v, want 0 0 true", i, a, w, ok)
				}
			}
			if cur := pl.Current(); cur != 0 {
				t.Errorf("Current %v, want 0", cur)
			}
			if got := pl.Faults(); len(got) != 1 || got[0].Kind != FaultFrozen {
				t.Errorf("Faults() = %v, want only frozen", got)
			}

			// Clearing frozen starts the fan through its normal start logic.
			pl.SetFaults(nil)
			if name == "stop" {
				run(pl, 1.0, ssFan.StartDelay-tick, tick)
				if pl.Shaft() != 0 {
					t.Fatalf("just before the full start delay: shaft %v, want 0", pl.Shaft())
				}
				run(pl, 1.0, 3*tick, tick)
				if pl.Shaft() <= 0 || !pl.Running() {
					t.Fatalf("after the start delay: shaft %v running %v, want rising", pl.Shaft(), pl.Running())
				}
			}
			run(pl, 1.0, 5*time.Second, tick)
			if want := ssFan.Curve.Up.At(1); math.Abs(pl.Shaft()-want) > 0.02*want {
				t.Errorf("5 s after clearing frozen: shaft %v, want within 2 %% of %v", pl.Shaft(), want)
			}
		})
	}
}

func TestFaultOutputs(t *testing.T) {
	ds := testDatasheet()

	// stuck: locked-rotor power, no airflow.
	st := NewPlant(ssTach(), 1, 7)
	run(st, 0.8, 5*time.Second, tick)
	st.SetFaults(Faults{kindFault(FaultStuck)})
	if a, w, ok := st.Outputs(); a != 0 || w != ds.PowerW || !ok {
		t.Errorf("stuck: Outputs = %v %v %v, want 0 %v true", a, w, ok, ds.PowerW)
	}
	ns := NewPlant(ssFan, 1, 7)
	ns.SetFaults(Faults{kindFault(FaultStuck)})
	if a, w, ok := ns.Outputs(); a != 0 || w != 0 || ok {
		t.Errorf("stuck without a datasheet: Outputs = %v %v %v, want 0 0 false", a, w, ok)
	}
	// unplugged wins over stuck.
	st.SetFaults(Faults{kindFault(FaultStuck), kindFault(FaultUnplugged)})
	if a, w, ok := st.Outputs(); a != 0 || w != 0 || !ok {
		t.Errorf("stuck + unplugged: Outputs = %v %v %v, want 0 0 true", a, w, ok)
	}

	// degraded and frozen follow the shaft by the fan laws.
	for _, f := range []Fault{kindFault(FaultDegraded, "max_rpm", 0.5, "tau", 1.0), kindFault(FaultFrozen)} {
		pl := NewPlant(ssTach(), 1, 7)
		run(pl, 0.8, 5*time.Second, tick)
		pl.SetFaults(Faults{f})
		for _, duty := range []float64{0.8, 0.3} {
			for i := 0; i < 500; i++ {
				pl.Step(duty, tick)
				a, w, ok := pl.Outputs()
				if a != ds.Airflow(pl.Shaft()) || w != ds.Power(pl.Shaft()) || !ok {
					t.Fatalf("%s: Outputs = %v %v %v, want the fan laws on shaft %v", f.Kind, a, w, ok, pl.Shaft())
				}
			}
		}
	}

	// Tach faults leave the outputs of a healthy twin untouched.
	for _, k := range FaultKinds {
		if k.Group != GroupTach {
			continue
		}
		a, b := NewPlant(ssTach(), 1, 7), NewPlant(ssTach(), 1, 7)
		b.SetFaults(Faults{{Kind: k.Kind, Params: k.Defaults()}})
		for i := 0; i < 1000; i++ {
			duty := 0.2 + 0.7*float64((i/250)%2)
			a.Step(duty, tick)
			b.Step(duty, tick)
			a1, w1, ok1 := a.Outputs()
			a2, w2, ok2 := b.Outputs()
			if a1 != a2 || w1 != w2 || ok1 != ok2 {
				t.Fatalf("%s: tick %d Outputs %v %v %v, healthy twin %v %v %v", k.Kind, i, a2, w2, ok2, a1, w1, ok1)
			}
		}
	}
}

func TestFaultParamsNeverEdited(t *testing.T) {
	p := ssTach()
	p.Curve.Down = Curve{{0.05, 250}, {0.5, 900}, {1, 1650}}
	p.Schema = 2
	before := p.Clone()
	for _, k := range FaultKinds {
		pl := NewPlant(p, 1, 7)
		run(pl, 0.8, 3*time.Second, tick)
		pl.SetFaults(Faults{{Kind: k.Kind, Params: k.Defaults()}})
		run(pl, 0.4, 3*time.Second, tick)
		if !reflect.DeepEqual(pl.Params(), p) {
			t.Errorf("%s: Plant.Params() differs from the params the plant was built with while the fault is set", k.Kind)
		}
		pl.SetFaults(nil)
		run(pl, 0.9, 3*time.Second, tick)
		if !reflect.DeepEqual(pl.Params(), p) {
			t.Errorf("%s: Plant.Params() differs from the params the plant was built with after the clear", k.Kind)
		}
	}
	// The caller's own params are never aliased by the plant's edits either.
	if !reflect.DeepEqual(p, before) {
		t.Error("the caller's curve was edited")
	}
}
