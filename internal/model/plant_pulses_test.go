package model

import (
	"testing"
	"time"
)

// TestPlantPulses pins Plant.Pulses: the cumulative kept pulse count, never drained by Frame, 0 for an
// ideal tach, and the cadence constants the offline replay shares with the engine.
func TestPlantPulses(t *testing.T) {
	if Tick != 10*time.Millisecond || FrameStep != 50*time.Millisecond || SampleStep != 100*time.Millisecond {
		t.Fatalf("cadence = %v %v %v, want 10ms 50ms 100ms", Tick, FrameStep, SampleStep)
	}

	t.Run("counts the revolutions of the shaft integral and Frame does not drain it", func(t *testing.T) {
		pl := NewPlant(tachFan(1200, 2, 0), 1, 21)
		run(pl, 1, 10*time.Second, Tick)
		n := pl.Pulses()
		// 1200 rpm * 2 pulses per revolution = 40 pulses a second; the spin-up takes well under a second.
		if n < 380 || n > 400 {
			t.Fatalf("Pulses = %d after 10 s at 1200 rpm, ppr 2, want about 390", n)
		}
		_ = pl.Frame()
		if got := pl.Pulses(); got != n {
			t.Errorf("Pulses = %d after Frame, want %d (never drained)", got, n)
		}
	})

	t.Run("a fan at rest counts none, an ideal tach counts none", func(t *testing.T) {
		pl := NewPlant(tachFan(1200, 2, 0), 1, 21)
		run(pl, 0, 5*time.Second, Tick)
		if n := pl.Pulses(); n != 0 {
			t.Errorf("Pulses = %d at rest, want 0", n)
		}
		ideal := NewPlant(idealFan(1200, 0.05), 1, 21)
		run(ideal, 1, 5*time.Second, Tick)
		if n := ideal.Pulses(); n != 0 {
			t.Errorf("ideal tach Pulses = %d, want 0", n)
		}
	})

	t.Run("a tach fault loses the pulses it loses", func(t *testing.T) {
		pl := NewPlant(tachFan(1200, 2, 0), 1, 21)
		pl.SetFaults(Faults{{Kind: FaultTachDead}})
		run(pl, 1, 5*time.Second, Tick)
		if n := pl.Pulses(); n != 0 {
			t.Errorf("Pulses = %d under tach_dead, want 0", n)
		}
	})
}
