package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/events"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
	"github.com/zeroflow/esphome-sil/internal/replay"
)

// newEquivalenceHarness is newSeededHarness with port 1 set to port1: an engine on the Manual clock with a
// connected, synced fake firmware, ports 2..4 on the default fan.
func newEquivalenceHarness(t *testing.T, port1 PortConfig, seed uint64) *harness {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "sil-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	busPath := filepath.Join(dir, "bus.sock")
	ports := []PortConfig{port1}
	for n := 2; n <= 4; n++ {
		ports = append(ports, PortConfig{Port: n, FanID: fanlib.DefaultFan, Fan: fanParams(t)})
	}
	clk := clock.NewManual()
	rec := &recorder{}
	eng := New(Config{Clock: clk, BusPath: busPath, Ports: ports, Emit: rec.emit, Seed: seed})
	ctx, cancel := context.WithCancel(context.Background())
	runErr := make(chan error, 1)
	go func() { runErr <- eng.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		tm := clock.NewReal().NewTimer(guard)
		defer tm.Stop()
		select {
		case <-runErr:
		case <-tm.C():
			t.Error("Run did not return after cancel")
		}
	})
	select {
	case <-eng.Ready():
	case err := <-runErr:
		t.Fatalf("engine stopped before it was ready: %v", err)
	}
	clk.BlockUntil(1)
	h := &harness{t: t, eng: eng, clk: clk, busPath: busPath, cancel: cancel, rec: rec}
	h.fw = h.dial()
	h.fw.session(fullManifest())
	waitUntil(t, "the manifest to be checked", func() bool { return h.eng.Snapshot().Synced })
	return h
}

// TestReplayMatchesEngine (ANLZ-03, SC2): replay.Run of a duty script gives exactly the samples and the rpm
// frames the running engine emits for port 1 on the Manual clock, for both Plant.Step paths. The engine is
// the reference; the comparison is == on every field, so any drift in command placement, per-tick order or
// cadence fails at the first differing index.
func TestReplayMatchesEngine(t *testing.T) {
	const seed = 7
	const end = 32 * time.Second
	steps := []struct {
		at   time.Duration
		duty float64
	}{
		{0, 0}, {2 * time.Second, 0.5}, {8 * time.Second, 0.2}, {14 * time.Second, 1.0},
		{20 * time.Second, 0.0}, {26 * time.Second, 0.7},
	}
	pulse, _, err := fanlib.LoadFile("../../testdata/fans-synthetic/arctic-p12-pwm-pst.toml")
	if err != nil {
		t.Fatalf("load schema 2 Arctic: %v", err)
	}
	cases := []struct {
		name string
		pc   PortConfig
		fan  model.Params
	}{
		{"pulse_tach", PortConfig{Port: 1, FanID: "arctic-v2-file", Fan: pulse}, pulse},
		{"ideal_tach", PortConfig{Port: 1, FanID: fanlib.DefaultFan, Fan: fanParams(t)}, fanParams(t)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "pulse_tach" && (tc.fan.Tach.PPR != 2 || tc.fan.Tach.NoiseRPM != 20) {
				t.Fatalf("the shipped Arctic has ppr %d noise %v, want 2 and 20", tc.fan.Tach.PPR, tc.fan.Tach.NoiseRPM)
			}
			if tc.name == "ideal_tach" && tc.fan.Tach.PPR != 0 {
				t.Fatalf("the ideal-tach fan has ppr %d, want 0", tc.fan.Tach.PPR)
			}
			h := newEquivalenceHarness(t, tc.pc, seed)
			var script replay.Script
			var at time.Duration
			for _, s := range steps {
				script = append(script, replay.Command{At: s.at, Duty: s.duty})
				h.advanceTo(s.at - at)
				at = s.at
				if s.at > 0 {
					h.setDuty(1, s.duty)
				}
			}
			h.advanceTo(end - at)

			tr := replay.Run(tc.fan, script, replay.Options{Port: 1, Seed: seed, Tick: model.Tick, End: end})

			// Samples: port 1 of every sample event, in order.
			evs := h.rec.of("sample")
			if len(evs) != len(tr.Samples) {
				t.Fatalf("samples: engine %d, replay %d", len(evs), len(tr.Samples))
			}
			if len(evs) != 320 {
				t.Fatalf("engine emitted %d samples over 32 s, want 320", len(evs))
			}
			sawTach := false
			for i, ev := range evs {
				got := ev.V.([]events.Sample)[0]
				want := tr.Samples[i]
				at := time.Duration(ev.T) * time.Microsecond
				if got.Duty == nil || got.RPM == nil {
					t.Fatalf("sample %d: engine duty/rpm nil while the firmware is connected", i)
				}
				if at != want.At || *got.Duty != want.Duty || *got.RPM != want.RPM {
					t.Fatalf("sample %d: engine {at %v duty %v rpm %v}, replay {at %v duty %v rpm %v}",
						i, at, *got.Duty, *got.RPM, want.At, want.Duty, want.RPM)
				}
				if (got.Tach == nil) != (want.Tach == nil) {
					t.Fatalf("sample %d: tach nil-ness differs: engine %v, replay %v", i, got.Tach, want.Tach)
				}
				if got.Tach != nil {
					sawTach = true
					if *got.Tach != *want.Tach {
						t.Fatalf("sample %d: tach engine %v, replay %v", i, *got.Tach, *want.Tach)
					}
				}
			}
			if tc.pc.Fan.Tach.PPR > 0 && !sawTach {
				t.Fatal("the pulse-tach run never produced a tach reading; the comparison proves nothing")
			}

			// Frames: the engine's port1.rpm frames after the hello snapshot, against the replay frames
			// passed through the same send-on-change rule (the snapshot set the last sent value to 0).
			frames := h.fw.rpmFrames("port1.rpm")
			if len(frames) == 0 {
				t.Fatal("the engine sent no port1.rpm frame")
			}
			if us, _ := frames[0].GetInt("t"); us != 0 {
				t.Fatalf("first port1.rpm frame is at %d us, want the hello snapshot at 0", us)
			}
			frames = frames[1:]
			type pt struct {
				t time.Duration
				v float32
			}
			var want []pt
			last := float32(0)
			for _, f := range tr.Frames {
				if v := float32(f.V); v != last {
					want = append(want, pt{f.At, v})
					last = v
				}
			}
			if len(frames) != len(want) {
				t.Fatalf("rpm frames: engine %d, replay %d (after send-on-change)", len(frames), len(want))
			}
			if len(want) < 20 {
				t.Fatalf("only %d rpm frames over 32 s, the comparison proves little", len(want))
			}
			for i, f := range frames {
				v, _ := f.GetF32("v")
				us, _ := f.GetInt("t")
				if got := (pt{time.Duration(us) * time.Microsecond, v}); got != want[i] {
					t.Fatalf("rpm frame %d: engine %+v, replay %+v", i, got, want[i])
				}
			}
		})
	}
}
