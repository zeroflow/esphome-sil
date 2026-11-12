package engine

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// The helpers of this file are prefixed fk so they never collide with the ones of faults_test.go.

// fkHarness is the engine with port 1 replugged to the load-test fixture (pulse tach ppr 2, noise 0,
// datasheet, 1700 rpm at duty 1.0) and settled at duty 1.0 for 10 s of sim time.
func fkHarness(t *testing.T) *harness {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fans-v2"))
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t) // loads the embedded default fan, so the override comes after it
	t.Setenv(fanlib.EnvFanDir, dir)
	replug(t, h, 1, "load-test")
	h.setDuty(1, 1.0)
	h.advanceTo(10 * time.Second)
	if p := h.eng.Snapshot().Ports[0]; p.Fan != "load-test" || math.Abs(p.RPM-1700) > 1 {
		t.Fatalf("setup: port 1 = %+v, want the load-test fan settled at 1700", p)
	}
	return h
}

// fkDo applies one fault op on port 1 through Engine.Do.
func fkDo(t *testing.T, h *harness, kind string, clear bool, kv ...any) {
	t.Helper()
	params := map[string]float64{}
	if k, ok := model.FaultKindOf(kind); ok {
		params = k.Defaults()
	}
	for i := 0; i < len(kv); i += 2 {
		params[kv[i].(string)] = kv[i+1].(float64)
	}
	doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 1, Kind: kind, Clear: clear, Params: params}}})
}

// fkFrame is one port1.rpm frame the fake firmware received: its sim time and value.
type fkFrame struct {
	at time.Duration
	v  float64
}

func fkFrames(h *harness) []fkFrame {
	var out []fkFrame
	for _, f := range h.fw.rpmFrames("port1.rpm") {
		ts, _ := f.GetInt("t")
		v, _ := f.GetNum("v")
		out = append(out, fkFrame{at: time.Duration(ts) * time.Microsecond, v: v})
	}
	return out
}

// fkWaitFrame waits until a frame satisfying pred has arrived and returns it.
func fkWaitFrame(t *testing.T, h *harness, what string, pred func(fkFrame) bool) fkFrame {
	t.Helper()
	var got fkFrame
	waitUntil(t, what, func() bool {
		for _, f := range fkFrames(h) {
			if pred(f) {
				got = f
				return true
			}
		}
		return false
	})
	return got
}

// fkMean is the time-weighted mean of the port1.rpm frames over [from, to]: the engine sends a frame
// only when the value changed, so a value holds until the next frame (what the firmware's 1 s mean
// does). It first waits until a frame at or after to has arrived, so every frame of the window did.
func fkMean(t *testing.T, h *harness, from, to time.Duration) float64 {
	t.Helper()
	fkWaitFrame(t, h, "a frame at the end of the mean window", func(f fkFrame) bool { return f.at >= to })
	cur, last, sum := 0.0, from, 0.0
	for _, f := range fkFrames(h) {
		switch {
		case f.at <= from:
			cur = f.v
		case f.at > to:
		default:
			sum += cur * (f.at - last).Seconds()
			last, cur = f.at, f.v
		}
	}
	sum += cur * (to - last).Seconds()
	return sum / (to - from).Seconds()
}

// fkMeanOver advances the clock by d and returns the mean of the frames from skip after the start of
// that stretch (the value of the old state is still held for the first frame) to 150 ms before its end
// (the tail may still be in flight on the socket).
func fkMeanOver(t *testing.T, h *harness, d, skip time.Duration) float64 {
	t.Helper()
	h.advanceTo(d)
	now := h.eng.Snapshot().SimTime
	return fkMean(t, h, now-d+skip, now-150*time.Millisecond)
}

func fkTachRPM(t *testing.T, h *harness) float64 {
	t.Helper()
	p := h.eng.Snapshot().Ports[0]
	if p.TachRPM == nil {
		t.Fatalf("port 1 TachRPM is nil: %+v", p)
	}
	return *p.TachRPM
}

func fkLoad(t *testing.T, h *harness) (air, pow float64) {
	t.Helper()
	p := h.eng.Snapshot().Ports[0]
	if p.AirflowM3h == nil || p.PowerW == nil {
		t.Fatalf("port 1 airflow/power nil: %+v", p)
	}
	return *p.AirflowM3h, *p.PowerW
}

// TestEngineFaultKindsMech: each mechanical and plug fault applied through Engine.Do reaches the
// snapshot and the rpm frames the firmware receives.
func TestEngineFaultKindsMech(t *testing.T) {
	h := fkHarness(t)

	// degraded{max_rpm 0.5}: half the curve (850 rpm at duty 1.0), reached with doubled taus.
	fkDo(t, h, model.FaultDegraded, false, "max_rpm", 0.5)
	if got := fkMeanOver(t, h, 15*time.Second, 10*time.Second); math.Abs(got-850) > 30 {
		t.Errorf("degraded: mean frames over the last seconds = %v, want 850 within 30", got)
	}
	if rpm := h.eng.Snapshot().Ports[0].RPM; math.Abs(rpm-850) > 1 {
		t.Fatalf("degraded: snapshot rpm = %v, want 850 within 1", rpm)
	}
	if got := h.eng.Snapshot().Ports[0].Faults; len(got) != 1 || got[0].Kind != model.FaultDegraded {
		t.Errorf("degraded: snapshot faults = %v", got)
	}

	// frozen replaces degraded and holds the 850 rpm whatever the duty does.
	fkDo(t, h, model.FaultFrozen, false)
	h.setDuty(1, 0.2)
	if got := fkMeanOver(t, h, 10*time.Second, 5*time.Second); math.Abs(got-850) > 30 {
		t.Errorf("frozen at duty 0.2: mean frames = %v, want the held 850 within 30", got)
	}
	if rpm := h.eng.Snapshot().Ports[0].RPM; math.Abs(rpm-850) > 1 {
		t.Fatalf("frozen: snapshot rpm = %v, want the held 850", rpm)
	}

	// unplugged: rpm, airflow and power are numbers at 0, and the frames fall to 0.
	fkDo(t, h, model.FaultUnplugged, false)
	s := h.eng.Snapshot().Ports[0]
	if s.RPM != 0 || s.State != "stopped" || s.AirflowM3h == nil || s.PowerW == nil || *s.AirflowM3h != 0 || *s.PowerW != 0 {
		t.Fatalf("unplugged: port 1 = %+v, want rpm 0 and airflow/power 0 as numbers", s)
	}
	at := h.eng.Snapshot().SimTime
	h.advanceTo(100 * time.Millisecond)
	if f := fkWaitFrame(t, h, "a 0 frame after the unplug", func(f fkFrame) bool { return f.at > at && f.v == 0 }); f.at > at+100*time.Millisecond {
		t.Errorf("first 0 frame at %v, want within 100 ms of the unplug at %v", f.at, at)
	}

	// Replug at duty 1.0: frozen would still hold the rest state at 0 (D-07 as amended), so it is cleared
	// first; clearing unplugged then starts the fan from rest towards 1700.
	fkDo(t, h, model.FaultFrozen, true)
	h.setDuty(1, 1.0)
	fkDo(t, h, model.FaultUnplugged, true)
	if got := h.eng.Snapshot().Ports[0]; got.RPM != 0 || len(got.Faults) != 0 {
		t.Fatalf("right after the replug: port 1 = %+v, want rest and no faults", got)
	}
	h.advanceTo(500 * time.Millisecond)
	if rpm := h.eng.Snapshot().Ports[0].RPM; rpm <= 100 || rpm >= 1700 {
		t.Errorf("0.5 s after the replug: rpm %v, want rising towards 1700", rpm)
	}
	h.advanceTo(10 * time.Second)
	if rpm := h.eng.Snapshot().Ports[0].RPM; math.Abs(rpm-1700) > 1 {
		t.Errorf("10 s after the replug: rpm %v, want 1700", rpm)
	}
}

// TestEngineFaultKindsTach: each tach fault applied through Engine.Do changes the frames and the tach
// reading of the snapshot while the shaft, airflow and power stay healthy.
func TestEngineFaultKindsTach(t *testing.T) {
	h := fkHarness(t)
	healthyAir, healthyPow := fkLoad(t, h)

	// tach_dead: the frames fall to 0 within 100 ms and the reading after the next full gate, the
	// shaft runs on.
	at := h.eng.Snapshot().SimTime
	fkDo(t, h, model.FaultTachDead, false)
	h.advanceTo(100 * time.Millisecond)
	if f := fkWaitFrame(t, h, "a 0 frame after tach_dead", func(f fkFrame) bool { return f.at > at && f.v == 0 }); f.at > at+100*time.Millisecond {
		t.Errorf("first 0 frame at %v, want within 100 ms of the fault at %v", f.at, at)
	}
	h.advanceTo(2100 * time.Millisecond)
	if r := fkTachRPM(t, h); r != 0 {
		t.Errorf("tach_dead: TachRPM %v after the next full gate, want 0", r)
	}
	if rpm := h.eng.Snapshot().Ports[0].RPM; math.Abs(rpm-1700) > 1 {
		t.Errorf("tach_dead: shaft rpm %v, want it to stay 1700", rpm)
	}
	if a, p := fkLoad(t, h); math.Abs(a-healthyAir) > 0.01 || math.Abs(p-healthyPow) > 0.001 {
		t.Errorf("tach_dead: airflow %v power %v, want the healthy %v %v", a, p, healthyAir, healthyPow)
	}
	if last := fkFrames(h); last[len(last)-1].v != 0 {
		t.Errorf("tach_dead: last frame %v, want 0", last[len(last)-1].v)
	}

	// wrong_ppr{ppr 4}: twice the pulses, so the firmware reads 3400.
	fkDo(t, h, model.FaultTachDead, true)
	fkDo(t, h, model.FaultWrongPPR, false, "ppr", 4.0)
	if got := fkMeanOver(t, h, 3*time.Second, time.Second); math.Abs(got-3400) > 30 {
		t.Errorf("wrong_ppr 4: mean frames = %v, want 3400 within 30", got)
	}
	if r := fkTachRPM(t, h); math.Abs(r-3400) > 30 {
		t.Errorf("wrong_ppr 4: TachRPM %v, want 3400 within 30", r)
	}
	if rpm := h.eng.Snapshot().Ports[0].RPM; math.Abs(rpm-1700) > 1 {
		t.Errorf("wrong_ppr: shaft rpm %v, want it to stay 1700", rpm)
	}

	// intermittent{loss 0.5}: about half the pulses, so the firmware reads about 850, jittering.
	fkDo(t, h, model.FaultWrongPPR, true)
	fkDo(t, h, model.FaultIntermittent, false, "loss", 0.5)
	if got := fkMeanOver(t, h, 11*time.Second, time.Second); math.Abs(got-850) > 85 {
		t.Errorf("intermittent 0.5: mean frames over 10 s = %v, want 850 within 10 %%", got)
	}
	if rpm := h.eng.Snapshot().Ports[0].RPM; math.Abs(rpm-1700) > 1 {
		t.Errorf("intermittent: shaft rpm %v, want it to stay 1700", rpm)
	}
	if a, p := fkLoad(t, h); math.Abs(a-healthyAir) > 0.01 || math.Abs(p-healthyPow) > 0.001 {
		t.Errorf("intermittent: airflow %v power %v, want the healthy %v %v", a, p, healthyAir, healthyPow)
	}
}
