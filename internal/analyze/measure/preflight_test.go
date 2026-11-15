package measure

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterfake"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// preflightBoard dials a fake device running fan p and returns the board on port, at 50 ms x 10 as `run`
// does.
func preflightBoard(t *testing.T, p model.Params, o meterfake.Options, port int) (*NativeBoard, *meterfake.Device) {
	t.Helper()
	if o.Name == "" {
		o.Name = nativeName
	}
	if o.MAC == "" {
		o.MAC = nativeMAC
	}
	if o.Port == 0 {
		o.Port = 1
	}
	dev := meterfake.New(t, p, 21, meterKey(), o)
	ctx := testCtx(t, 120*time.Second)
	m, err := DialMeter(ctx, dev.Addr(), meterKey(), clock.NewReal(), MeterOptions{})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { m.Close() })
	b, err := NewNativeBoard(ctx, m, NativeOptions{Port: port, Board: nativeBoard, Date: "2026-11-14", SampleMS: 50, Batch: 10, AbortBudget: time.Second})
	if err != nil {
		t.Fatalf("board: %v", err)
	}
	return b, dev
}

// withTau is the Arctic fan with a slower rise: a stopped fan climbs to full speed over about 4 x tau.
func withTau(t *testing.T, tau float64) model.Params {
	t.Helper()
	p := loadFan(t, arcticPath)
	p.TauUp = tau
	return p
}

// TestPreflightBand pins both sides of each edge: a band end is inclusive, one pulse over a 3 s window is not.
func TestPreflightBand(t *testing.T) {
	o := PreflightOptions{BaseMaxRPM: 1000, Tolerance: 0.30}
	band := o.Band()
	if band != [2]float64{700, 1300} {
		t.Fatalf("band = %v, want 700..1300", band)
	}
	// 3 s at 2 pulses per revolution: one pulse is 10 rpm.
	for _, c := range []struct {
		pulses float64
		want   bool
	}{{69, false}, {70, true}, {100, true}, {130, true}, {131, false}} {
		if rpm := windowRPM(c.pulses, 3*time.Second); inBand(rpm, band) != c.want {
			t.Errorf("%g pulses in 3 s = %g rpm: in band = %v, want %v", c.pulses, rpm, !c.want, c.want)
		}
	}
	// The bands of a tolerance that does not sum exactly in floats (0.3 + 1 is 1.3 + 1e-16) keep their ends.
	for _, base := range []float64{1800, 2000, 2900, 1234.5} {
		b := PreflightOptions{BaseMaxRPM: base, Tolerance: 0.30}.Band()
		if !inBand(b[0], b) || !inBand(b[1], b) {
			t.Errorf("base %g: ends of %v are outside it", base, b)
		}
	}
	free := PreflightOptions{MinRPM: 300, MaxRPM: 5000}.Band()
	if free != [2]float64{300, 5000} || !inBand(300, free) || !inBand(5000, free) || inBand(299.9, free) || inBand(5000.1, free) {
		t.Errorf("band without --base = %v", free)
	}
}

// TestPreflight runs the preflight against the fake device.
func TestPreflight(t *testing.T) {
	arctic := loadFan(t, arcticPath)

	t.Run("the base fan on port 1 passes", func(t *testing.T) {
		b, dev := preflightBoard(t, arctic, meterfake.Options{}, 1)
		res, err := Preflight(testCtx(t, 60*time.Second), b, PreflightOptions{Port: 1, BaseMaxRPM: arctic.MaxRPM, Tolerance: 0.30})
		if err != nil {
			t.Fatalf("preflight: %v", err)
		}
		if !res.Pass || !res.Settled || res.RPM < 0.9*arctic.MaxRPM || res.RPM > 1.1*arctic.MaxRPM {
			t.Fatalf("result = %+v, want a pass near %g rpm", res, arctic.MaxRPM)
		}
		if res.Others != [4]int64{} || res.Band != [2]float64{0.7 * arctic.MaxRPM, 1.3 * arctic.MaxRPM} {
			t.Errorf("others %v band %v", res.Others, res.Band)
		}
		// The hold was ended with X while connected, and the board is idle at 100 % for the plan.
		cmds := dev.Commands()
		if len(cmds) != 4 || cmds[0] != "I" || !strings.HasPrefix(cmds[1], "C,") || !strings.HasPrefix(cmds[2], "Q,1999,1,1,") || cmds[3] != "X" {
			t.Errorf("commands = %v, want I, C, the hold under segment 1999, X", cmds)
		}
		if dev.Duties() != [4]float64{1, 1, 1, 1} {
			t.Errorf("duties = %v", dev.Duties())
		}
		if st := b.Stats(); st.Records != 0 || st.Holes != 0 || st.OtherPulses != [4]int64{} {
			t.Errorf("the preflight changed the run's stats: %+v", st)
		}
	})

	t.Run("the plan runs after the preflight", func(t *testing.T) {
		b, _ := preflightBoard(t, arctic, meterfake.Options{}, 1)
		ctx := testCtx(t, 60*time.Second)
		if res, err := Preflight(ctx, b, PreflightOptions{Port: 1, MinRPM: 300, MaxRPM: 5000}); err != nil || !res.Pass {
			t.Fatalf("preflight: %+v %v", res, err)
		}
		var out bytes.Buffer
		sum, err := Run(ctx, b, shortPlan(), "t", &out)
		if err != nil || sum.Segments != 6 {
			t.Fatalf("run after the preflight: %+v %v", sum, err)
		}
		rec := readBack(t, out.Bytes())
		if rec.Gaps != 0 || len(rec.Cmds) != 6 || b.Stats().Holes != 0 {
			t.Errorf("recording after the preflight: %d gaps, %d cmds, stats %+v", rec.Gaps, len(rec.Cmds), b.Stats())
		}
	})

	t.Run("without a base the band is 300 to 5000 and the flags move it", func(t *testing.T) {
		slow := loadFan(t, arcticPath)
		slow.Curve = model.Curves{} // the legacy straight line from MinDuty to MaxRPM
		slow.MinRPM, slow.MaxRPM = 100, 200
		b, _ := preflightBoard(t, slow, meterfake.Options{}, 1)
		res, err := Preflight(testCtx(t, 60*time.Second), b, PreflightOptions{Port: 1, MinRPM: 300, MaxRPM: 5000})
		if err != nil {
			t.Fatal(err)
		}
		if res.Pass || res.Why != "band" || res.RPM < 150 || res.RPM > 250 || !strings.Contains(res.Msg, "outside 300..5000") {
			t.Errorf("a 200 rpm fan against 300..5000: %+v", res)
		}
		b2, _ := preflightBoard(t, slow, meterfake.Options{}, 1)
		res, err = Preflight(testCtx(t, 60*time.Second), b2, PreflightOptions{Port: 1, MinRPM: 100, MaxRPM: 5000})
		if err != nil || !res.Pass {
			t.Errorf("--preflight-min-rpm 100: %+v %v", res, err)
		}
	})

	t.Run("another port that counts is named with its count", func(t *testing.T) {
		b, dev := preflightBoard(t, arctic, meterfake.Options{OtherPortPulsesPerS: [4]float64{0, 25, 0, 0}}, 1)
		res, err := Preflight(testCtx(t, 60*time.Second), b, PreflightOptions{Port: 1, MinRPM: 300, MaxRPM: 5000})
		if err != nil {
			t.Fatal(err)
		}
		if res.Pass || res.Why != "others" || res.Others[1] < 25 || res.Others[0] != 0 || !strings.Contains(res.Msg, "port 2 counted") {
			t.Errorf("result = %+v", res)
		}
		if dev.Duties() != [4]float64{1, 1, 1, 1} {
			t.Errorf("duties = %v", dev.Duties())
		}
	})

	t.Run("a fan on another port than the chosen one reads 0", func(t *testing.T) {
		b, _ := preflightBoard(t, arctic, meterfake.Options{Port: 1}, 3)
		res, err := Preflight(testCtx(t, 60*time.Second), b, PreflightOptions{Port: 3, MinRPM: 300, MaxRPM: 5000})
		if err != nil {
			t.Fatal(err)
		}
		if res.Pass || res.RPM != 0 || res.Others[0] == 0 || !strings.Contains(res.Msg, "port 3 reads 0 rpm") || !strings.Contains(res.Msg, "port 1 counted") {
			t.Errorf("result = %+v", res)
		}
		if res.SettleS > 4 {
			t.Errorf("a silent port took %.1f s to refuse: it should not wait for the whole bound", res.SettleS)
		}
	})

	t.Run("a fan that is climbing is not judged until it has settled", func(t *testing.T) {
		// tau 5 s: a stopped fan reads about a fifth of its speed in the first second and is within 2 % of the
		// top after about 20 s (the real fan: 760 rpm in the first second and 2000 at 16 s, F-07).
		b, dev := preflightBoard(t, withTau(t, 5), meterfake.Options{}, 1)
		res, err := Preflight(testCtx(t, 60*time.Second), b, PreflightOptions{Port: 1, BaseMaxRPM: arctic.MaxRPM, Tolerance: 0.30})
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("tau 5: settle %.1f s, rpm %.0f, readings %.0f", res.SettleS, res.RPM, res.Readings)
		if len(res.Readings) < 8 || res.Readings[0] > res.Band[0] {
			t.Fatalf("readings %v: the first second should read below the band %v", res.Readings, res.Band)
		}
		if !res.Pass || !res.Settled || res.SettleS < 8 || res.RPM < 0.9*arctic.MaxRPM {
			t.Errorf("result = %+v: want a pass after it settled (not at the first reading), near %g rpm", res, arctic.MaxRPM)
		}
		if dev.Duties() != [4]float64{1, 1, 1, 1} {
			t.Errorf("duties = %v", dev.Duties())
		}
	})

	t.Run("a fan that does not settle inside the bound is refused with its readings", func(t *testing.T) {
		b, _ := preflightBoard(t, withTau(t, 5), meterfake.Options{}, 1)
		res, err := Preflight(testCtx(t, 60*time.Second), b, PreflightOptions{Port: 1, BaseMaxRPM: arctic.MaxRPM, Tolerance: 0.30, SettleMax: 6 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		if res.Pass || res.Settled || res.Why != "settle" || len(res.Readings) != 6 || !strings.Contains(res.Msg, "did not settle within 6s") {
			t.Errorf("result = %+v", res)
		}
	})

	t.Run("a fan already at speed is read after the minimum settle only", func(t *testing.T) {
		b, _ := preflightBoard(t, arctic, meterfake.Options{}, 1)
		res, err := Preflight(testCtx(t, 60*time.Second), b, PreflightOptions{Port: 1, MinRPM: 300, MaxRPM: 5000, Settle: 4 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		if !res.Pass || res.SettleS < 4 {
			t.Errorf("result = %+v: the settle must not end before 4 s", res)
		}
	})

	t.Run("a cancelled context ends the preflight with the context error", func(t *testing.T) {
		b, _ := preflightBoard(t, arctic, meterfake.Options{}, 1)
		ctx, cancel := clock.WithTimeout(testCtx(t, 60*time.Second), clock.NewReal(), time.Nanosecond)
		defer cancel()
		if _, err := Preflight(ctx, b, PreflightOptions{Port: 1, MinRPM: 300, MaxRPM: 5000}); err == nil {
			t.Error("no error from a cancelled context")
		}
	})
}
