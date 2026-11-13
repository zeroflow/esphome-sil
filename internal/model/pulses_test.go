package model

import (
	"math"
	"testing"
	"time"
)

// TestPulsesCumulative: the cumulative kept pulse count never decreases, over a duty script that starts,
// runs, stops and restarts the fan, and it grows only while the shaft turns.
func TestPulsesCumulative(t *testing.T) {
	pl := NewPlant(tachFan(1200, 2, 20), 1, 7)
	prev := pl.Pulses()
	var grew bool
	for k := 0; k < 3000; k++ {
		duty := 0.0
		if (k/500)%2 == 1 { // 5 s at rest, 5 s running, ...
			duty = 0.6
		}
		pl.Step(duty, Tick)
		n := pl.Pulses()
		if n < prev {
			t.Fatalf("step %d: Pulses fell from %d to %d", k, prev, n)
		}
		grew = grew || n > prev
		prev = n
	}
	if !grew || prev == 0 {
		t.Fatalf("Pulses = %d after a script that runs the fan for 15 s, want it to have grown", prev)
	}
	// Idle stretch: the shaft is at rest long after the last run, so the count stops growing.
	before := pl.Pulses()
	run(pl, 0, 30*time.Second, Tick)
	after := pl.Pulses()
	if pl.Shaft() > 0 || after-before > 2 {
		t.Fatalf("Pulses grew %d at rest (shaft %v), want at most the spin-down tail", after-before, pl.Shaft())
	}
}

// TestPulsesMatchFrames: the pulses Frame drains, summed over every frame, are the cumulative count. A frame
// value is pulses*60/(BoardPPR*elapsed), so each one converts back to a whole number of pulses.
func TestPulsesMatchFrames(t *testing.T) {
	pl := NewPlant(tachFan(1200, 2, 20), 1, 7)
	const frame = 50 * time.Millisecond
	var drained int64
	for k := 0; k < 1200; k++ { // 60 s, frames every 50 ms of plant time
		run(pl, 0.7, frame, Tick)
		v := pl.Frame()
		p := v * BoardPPR * frame.Seconds() / 60
		if math.Abs(p-math.Round(p)) > 1e-6 {
			t.Fatalf("frame %d: value %v is %v pulses, want a whole number", k, v, p)
		}
		drained += int64(math.Round(p))
		if got := pl.Pulses(); got != drained {
			t.Fatalf("frame %d: Pulses %d, frames drained %d", k, got, drained)
		}
	}
	if drained < 1000 {
		t.Fatalf("only %d pulses over 60 s at 1200 rpm, the test would prove little", drained)
	}
}

// TestPulsesUnderTachFaults: the count is of kept pulses, so tach_dead keeps none while the shaft turns,
// intermittent loss keeps (1 - loss) of them and wrong_ppr counts at the wrong pulses per revolution.
func TestPulsesUnderTachFaults(t *testing.T) {
	const total = 120 * time.Second
	count := func(f ...Fault) (int64, *Plant) {
		pl := NewPlant(tachFan(1200, 2, 0), 1, 7)
		if len(f) > 0 {
			pl.SetFaults(Faults(f))
		}
		run(pl, 0.5, total, Tick)
		return pl.Pulses(), pl
	}
	healthy, _ := count()
	if healthy < 4000 {
		t.Fatalf("healthy count %d over %v, want about 4800", healthy, total)
	}

	t.Run("tach_dead", func(t *testing.T) {
		pl := NewPlant(tachFan(1200, 2, 0), 1, 7)
		pl.SetFaults(Faults{kindFault(FaultTachDead)})
		for k := 0; k < 12000; k++ {
			pl.Step(0.5, Tick)
			if n := pl.Pulses(); n != 0 {
				t.Fatalf("step %d: Pulses = %d under tach_dead, want 0 (shaft %v)", k, n, pl.Shaft())
			}
		}
		if pl.Shaft() <= 0 {
			t.Fatal("the shaft is not turning, the test proves nothing")
		}
	})

	t.Run("intermittent", func(t *testing.T) {
		n, _ := count(kindFault(FaultIntermittent, "loss", 0.5))
		if n >= healthy {
			t.Fatalf("intermittent loss 0.5 kept %d, healthy %d: want fewer", n, healthy)
		}
		if r := float64(n) / float64(healthy); math.Abs(r-0.5) > 0.05 {
			t.Errorf("kept fraction %v (%d of %d), want 0.5 +- 0.05", r, n, healthy)
		}
	})

	t.Run("wrong_ppr", func(t *testing.T) {
		n, _ := count(kindFault(FaultWrongPPR, "ppr", 4.0))
		if r := float64(n) / float64(healthy); math.Abs(r-2) > 0.05 {
			t.Errorf("wrong_ppr 4 on a ppr 2 fan counted %d vs healthy %d (ratio %v), want about 2", n, healthy, r)
		}
	})
}

// TestPulsesIdealTach: an ideal-tach fan has no pulse train, so Pulses stays 0 while the shaft turns.
func TestPulsesIdealTach(t *testing.T) {
	pl := NewPlant(idealFan(1200, 0.05), 1, 7)
	run(pl, 1, 20*time.Second, Tick)
	if pl.Shaft() <= 0 {
		t.Fatal("the ideal fan is not turning, the test proves nothing")
	}
	if n := pl.Pulses(); n != 0 {
		t.Fatalf("ideal tach Pulses = %d, want 0", n)
	}
}
