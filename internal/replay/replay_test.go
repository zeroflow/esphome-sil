package replay_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/measure"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
	"github.com/zeroflow/esphome-sil/internal/replay"
)

// arctic is the shipped schema 2 Arctic P12 (pulse tach, ppr 2, noise_rpm 20).
func arctic(t *testing.T) model.Params {
	t.Helper()
	p, _, err := fanlib.LoadFile("../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml")
	if err != nil {
		t.Fatalf("load the Arctic: %v", err)
	}
	return p
}

// planScript is the duty timeline of a plan: segment i starts where the dwells of the segments before it end.
func planScript(plan []float64, duties []float64) (replay.Script, time.Duration) {
	var s replay.Script
	var at time.Duration
	for i, d := range plan {
		s = append(s, replay.Command{At: at, Duty: duties[i]})
		at += time.Duration(d * float64(time.Second))
	}
	return s, at
}

func defaultPlanScript() (replay.Script, time.Duration) {
	var dwell, duty []float64
	for _, sg := range measure.DefaultPlan().Segments {
		dwell = append(dwell, sg.DwellS)
		duty = append(duty, sg.Duty)
	}
	return planScript(dwell, duty)
}

// TestReplayDeterministic: the same params, script and options give a DeepEqual trace; another seed gives
// another pulse count series for a fan with noise.
func TestReplayDeterministic(t *testing.T) {
	p := arctic(t)
	s, _ := defaultPlanScript()
	o := replay.Options{Port: 1, Seed: 3, End: 120 * time.Second}
	a, b := replay.Run(p, s, o), replay.Run(p, s, o)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("two Run calls on the same inputs returned different traces")
	}
	if len(a.Samples) != 1200 || len(a.Pulses) != 12001 || a.Pulses[len(a.Pulses)-1] == 0 {
		t.Fatalf("trace has %d samples, %d pulse points, last pulses %d: the test would prove little",
			len(a.Samples), len(a.Pulses), a.Pulses[len(a.Pulses)-1])
	}
	o.Seed = 4
	if c := replay.Run(p, s, o); reflect.DeepEqual(a.Pulses, c.Pulses) {
		t.Fatal("seed 3 and seed 4 gave the same pulse counts with noise_rpm 20")
	}
}

// TestReplayTickIndependent (RESEARCH Finding 2): over the whole 1245 s default plan the cumulative pulse
// count at a 100 ms tick and at the 10 ms tick differ by at most one pulse at every common 100 ms point.
func TestReplayTickIndependent(t *testing.T) {
	p := arctic(t)
	s, total := defaultPlanScript()
	if total != 1245*time.Second {
		t.Fatalf("default plan lasts %v, want 1245 s", total)
	}
	coarse := replay.Run(p, s, replay.Options{Port: 1, Seed: 3, Tick: 100 * time.Millisecond, End: total, CountsOnly: true})
	fine := replay.Run(p, s, replay.Options{Port: 1, Seed: 3, Tick: model.Tick, End: total, CountsOnly: true})
	if len(coarse.Pulses) != 12451 || len(fine.Pulses) != 124501 {
		t.Fatalf("pulse series have %d and %d points, want 12451 and 124501", len(coarse.Pulses), len(fine.Pulses))
	}
	if fine.Pulses[len(fine.Pulses)-1] < 10000 {
		t.Fatalf("only %d pulses over the plan, the bound would prove little", fine.Pulses[len(fine.Pulses)-1])
	}
	worst := int64(0)
	for k := range coarse.Pulses {
		d := coarse.Pulses[k] - fine.Pulses[10*k]
		if d < 0 {
			d = -d
		}
		worst = max(worst, d)
		if d > 1 {
			t.Fatalf("at %v the pulse counts differ by %d (100 ms tick %d, 10 ms tick %d), want at most 1",
				time.Duration(k)*100*time.Millisecond, d, coarse.Pulses[k], fine.Pulses[10*k])
		}
	}
	t.Logf("worst difference %d pulse over %d points", worst, len(coarse.Pulses))
}

// TestReplayCommandPlacement: a command takes effect on the first step that starts at or after its time. The
// reference is the plant stepped by hand with the duty switched at the step that starts at 110 ms.
func TestReplayCommandPlacement(t *testing.T) {
	p := arctic(t)

	t.Run("105 ms applies to the step starting at 110 ms", func(t *testing.T) {
		const seed = 5
		tr := replay.Run(p, replay.Script{{At: 0, Duty: 0}, {At: 105 * time.Millisecond, Duty: 1}},
			replay.Options{Port: 1, Seed: seed, End: time.Second})
		ref := model.NewPlant(p, 1, seed)
		var want []float64
		for k := 0; k < 100; k++ {
			duty := 0.0
			if k >= 11 { // the step starting at 110 ms is index 11
				duty = 1
			}
			ref.Step(duty, model.Tick)
			if k == 10 && ref.Shaft() != 0 {
				t.Fatalf("shaft %v after the 100..110 ms step, want rest", ref.Shaft())
			}
			if (k+1)%10 == 0 {
				want = append(want, ref.Shaft())
			}
		}
		if len(tr.Samples) != len(want) {
			t.Fatalf("%d samples, want %d", len(tr.Samples), len(want))
		}
		for i, s := range tr.Samples {
			if s.RPM != want[i] {
				t.Fatalf("sample %d (%v): rpm %v, reference %v", i, s.At, s.RPM, want[i])
			}
		}
		if want[len(want)-1] == 0 {
			t.Fatal("the reference never spun up, the test would prove nothing")
		}
	})

	t.Run("on a running fan a command between ticks equals the next tick and not the one before", func(t *testing.T) {
		run := func(at time.Duration) replay.Trace {
			return replay.Run(p, replay.Script{{At: 0, Duty: 0.5}, {At: at, Duty: 1}},
				replay.Options{Port: 1, Seed: 5, End: 8 * time.Second})
		}
		between, next, onEdge := run(5005*time.Millisecond), run(5010*time.Millisecond), run(5000*time.Millisecond)
		if !reflect.DeepEqual(between, next) {
			t.Error("a command at 5.005 s differs from one at 5.010 s, want identical (it applies to the step starting at 5.010 s)")
		}
		if reflect.DeepEqual(onEdge, next) {
			t.Error("a command at 5.000 s equals one at 5.010 s, want it to apply one step earlier")
		}
		if !reflect.DeepEqual(onEdge, run(4995*time.Millisecond)) {
			t.Error("a command at 4.995 s differs from one at 5.000 s, want identical (a command on a tick edge applies to the step that starts there)")
		}
	})
}

// TestReplayCountsOnly: CountsOnly gives the same Pulses as the full run and no frames or samples.
func TestReplayCountsOnly(t *testing.T) {
	p := arctic(t)
	s, _ := defaultPlanScript()
	o := replay.Options{Port: 1, Seed: 3, End: 90 * time.Second}
	full := replay.Run(p, s, o)
	o.CountsOnly = true
	lean := replay.Run(p, s, o)
	if !reflect.DeepEqual(full.Pulses, lean.Pulses) {
		t.Fatal("CountsOnly changed the pulse counts")
	}
	if lean.Frames != nil || lean.Samples != nil {
		t.Fatalf("CountsOnly returned %d frames and %d samples, want nil for both", len(lean.Frames), len(lean.Samples))
	}
	if len(full.Frames) == 0 || len(full.Samples) == 0 {
		t.Fatal("the full run has no frames or samples, the comparison proves nothing")
	}
}
