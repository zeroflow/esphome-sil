package measure

import (
	"bytes"
	"context"
	"errors"
	"net"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterfake"
	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/apiclient/apiproto"
	"github.com/zeroflow/esphome-sil/internal/apiclient/apitest"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/model"
)

const (
	nativeName  = "bench-labcar-e41c7a"
	nativeMAC   = "DE:AD:BE:EF:12:34"
	nativeBoard = "wifi-fancontroller-rev4.0b"
)

// meterKey is the board key of the tests.
func meterKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(0x30 + i)
	}
	return k
}

// shortPlan is a plan of six segments and 12 s, enough to cross every kind of switch.
func shortPlan() recording.Plan {
	return recording.Plan{Name: "short", Segments: []recording.Segment{
		{Role: recording.RoleRest, Duty: 0, DwellS: 2},
		{Role: recording.RoleStep, Duty: 0.5, DwellS: 2},
		{Role: recording.RoleStep, Duty: 0.9, DwellS: 2},
		{Role: recording.RoleTop, Duty: 1, DwellS: 3},
		{Role: recording.RoleStep, Duty: 0.35, DwellS: 2},
		{Role: recording.RoleRest, Duty: 0, DwellS: 1},
	}}
}

// testCtx is a context that ends after d of real time (the wall-clock lint allows clock methods only).
func testCtx(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), clock.NewReal(), d)
	t.Cleanup(cancel)
	return ctx
}

// fakeDevice starts a fake measuring device for the Arctic fan with the tracer seed.
func fakeDevice(t *testing.T, o meterfake.Options) *meterfake.Device {
	t.Helper()
	if o.Name == "" {
		o.Name = nativeName
	}
	if o.MAC == "" {
		o.MAC = nativeMAC
	}
	return meterfake.New(t, loadFan(t, arcticPath), 21, meterKey(), o)
}

// nativeRun dials the device on clk, builds a NativeBoard for port and runs plan; it returns the recording
// bytes, the board and the error of Run. A failure to dial or configure is returned with a nil board.
func nativeRun(ctx context.Context, t *testing.T, dev *meterfake.Device, clk clock.Clock, port int, plan recording.Plan) ([]byte, *NativeBoard, error) {
	t.Helper()
	m, err := DialMeter(ctx, dev.Addr(), meterKey(), clk, MeterOptions{})
	if err != nil {
		return nil, nil, err
	}
	defer m.Close()
	b, err := NewNativeBoard(ctx, m, NativeOptions{Port: port, Board: nativeBoard, Date: "2026-11-14", SampleMS: 100, Batch: 5})
	if err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	_, err = Run(ctx, b, plan, "t", &out)
	return out.Bytes(), b, err
}

// meterError finds the MeterError in err and fails the test when there is none.
func meterError(t *testing.T, err error) *MeterError {
	t.Helper()
	var me *MeterError
	if !errors.As(err, &me) {
		t.Fatalf("got %v, want a *MeterError", err)
	}
	return me
}

// readBack parses recording bytes.
func readBack(t *testing.T, data []byte) *recording.Recording {
	t.Helper()
	rec, err := recording.Read(bytes.NewReader(data), "native")
	if err != nil {
		t.Fatalf("the recording does not read back: %v", err)
	}
	return rec
}

// TestNativeBoardEquivalence: on a lossless link a NativeBoard over the fake device records exactly what a
// FakeBoard with an 11-bit PWM records for the same fan, seed and plan: the same cmd lines, the same sample
// lines (the stock reading r left out), and a header that differs only in board, date and ESPHome.
func TestNativeBoardEquivalence(t *testing.T) {
	plan := HoldoutPlan()
	dev := fakeDevice(t, meterfake.Options{})
	nat, _, err := nativeRun(testCtx(t, 120*time.Second), t, dev, clock.NewReal(), 1, plan)
	if err != nil {
		t.Fatalf("native run: %v", err)
	}

	fb, err := NewFakeBoard(loadFan(t, arcticPath), 1, 21, ms100)
	if err != nil {
		t.Fatal(err)
	}
	if err := fb.SetDutyBits(11); err != nil {
		t.Fatal(err)
	}
	var fake bytes.Buffer
	if _, err := Run(context.Background(), fb, plan, "t", &fake); err != nil {
		t.Fatal(err)
	}

	a, b := readBack(t, nat), readBack(t, fake.Bytes())
	if !reflect.DeepEqual(a.Header.Plan, b.Header.Plan) {
		t.Error("the headers name different plans")
	}
	if !reflect.DeepEqual(a.Cmds, b.Cmds) {
		t.Errorf("cmd lines differ: native %v\nfake %v", a.Cmds[:3], b.Cmds[:3])
	}
	for i := range b.Samples {
		b.Samples[i].R = nil
	}
	if len(a.Samples) != len(b.Samples) {
		t.Fatalf("%d native samples, %d fake samples", len(a.Samples), len(b.Samples))
	}
	for i := range a.Samples {
		if a.Samples[i] != b.Samples[i] {
			t.Fatalf("sample %d: native %+v, fake %+v", i, a.Samples[i], b.Samples[i])
		}
	}
	if a.Gaps != 0 {
		t.Errorf("%d gaps on a lossless link", a.Gaps)
	}
}

// TestNativeBoardGapsKept: a lost batch stays a hole in the recording (D-15): the seq values on both sides
// are the board's own, no sample sits at the lost times, and the stats count the hole.
func TestNativeBoardGapsKept(t *testing.T) {
	dev := fakeDevice(t, meterfake.Options{DropPublishes: []int{3}})
	data, b, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clock.NewReal(), 1, shortPlan())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	rec := readBack(t, data)
	// The third publish holds seq 11 to 15, device time 1.1 s to 1.5 s.
	if rec.Gaps != 5 {
		t.Errorf("Gaps = %d, want the 5 records of the lost publish", rec.Gaps)
	}
	var before, after int64
	for i, s := range rec.Samples {
		if s.T >= 1_100_000 && s.T <= 1_500_000 {
			t.Errorf("sample seq %d at %d us sits in the lost interval", s.Seq, s.T)
		}
		if s.Seq == 10 {
			before = s.Seq
			if rec.Samples[i+1].Seq != 16 {
				t.Errorf("seq after the hole = %d, want 16", rec.Samples[i+1].Seq)
			}
		}
		if s.Seq == 16 {
			after = s.Seq
		}
	}
	if before != 10 || after != 16 {
		t.Errorf("seq 10 and 16 not both present (%d, %d)", before, after)
	}
	if got := b.Stats().Holes; got != rec.Gaps {
		t.Errorf("Stats().Holes = %d, want the recording's %d", got, rec.Gaps)
	}
}

// TestNativeBoardEndEarly: a device that ends the plan before its last segment stops the run with
// measurement_invalid naming the segment.
func TestNativeBoardEndEarly(t *testing.T) {
	dev := fakeDevice(t, meterfake.Options{EndEarlyAt: 3})
	_, _, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clock.NewReal(), 1, shortPlan())
	me := meterError(t, err)
	if me.Code != CodeMeasurementInvalid || me.Detail["segment"] != 3 || !strings.Contains(me.Msg, "segment 3") {
		t.Fatalf("got %+v, want measurement_invalid naming segment 3", me)
	}
}

// TestNativeBoardStale: a board that goes silent mid-run is board_unreachable after the stale timeout, which
// runs on the injected clock.
func TestNativeBoardStale(t *testing.T) {
	dev := fakeDevice(t, meterfake.Options{Silent: true, SilentAfter: 5 * time.Second})
	clk := clock.NewManual()
	done := make(chan error, 1)
	go func() {
		_, _, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clk, 1, shortPlan())
		done <- err
	}()
	select {
	case <-dev.Silenced():
	case err := <-done:
		t.Fatalf("the run ended before the board went silent: %v", err)
	case <-testCtx(t, 30*time.Second).Done():
		t.Fatal("the board never went silent")
	}
	real := clock.NewReal()
	ctx := testCtx(t, 30*time.Second)
	var err error
loop:
	for {
		select {
		case err = <-done:
			break loop
		default:
		}
		clk.Advance(time.Second)
		if real.Sleep(ctx, 2*time.Millisecond) != nil {
			t.Fatal("no stale error after the clock moved on")
		}
	}
	me := meterError(t, err)
	if me.Code != CodeBoardUnreachable || !strings.Contains(me.Msg, "no data from the board for 5s") {
		t.Fatalf("got %+v", me)
	}
}

// TestNativeBoardReboot: a device that restarts mid-run (time and seq begin again, an fs boot event) is
// board_unreachable.
func TestNativeBoardReboot(t *testing.T) {
	dev := fakeDevice(t, meterfake.Options{RebootAt: 5 * time.Second})
	_, _, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clock.NewReal(), 1, shortPlan())
	me := meterError(t, err)
	if me.Code != CodeBoardUnreachable || !strings.Contains(me.Msg, "the board restarted") {
		t.Fatalf("got %+v", me)
	}
}

// TestNativeBoardFirmwareMismatch: a board that is not the measuring firmware this client speaks is
// board_firmware_mismatch, and the stock cross-check layouts of the firmware both work.
func TestNativeBoardFirmwareMismatch(t *testing.T) {
	for _, c := range []struct {
		name string
		o    meterfake.Options
		want string
	}{
		{"missing events entity", meterfake.Options{OmitEntity: "Meter Events"}, "Meter Events"},
		{"info proto 2", meterfake.Options{Proto: 2}, "proto=2"},
		{"no stock sensor", meterfake.Options{StockPorts: []int{}}, "Stock Fan 1 Speed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dev := fakeDevice(t, c.o)
			_, _, err := nativeRun(testCtx(t, 30*time.Second), t, dev, clock.NewReal(), 1, shortPlan())
			me := meterError(t, err)
			if me.Code != CodeBoardFirmwareMismatch || !strings.Contains(me.Msg, c.want) {
				t.Fatalf("got %+v, want board_firmware_mismatch naming %q", me, c.want)
			}
		})
	}
	t.Run("one stock sensor on port 1", func(t *testing.T) {
		dev := fakeDevice(t, meterfake.Options{StockPorts: []int{1}})
		data, b, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clock.NewReal(), 1, shortPlan())
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		readBack(t, data)
		for _, s := range b.Stats().Stock {
			if s.Port != 1 {
				t.Errorf("stock reading of port %d from a board with only port 1", s.Port)
			}
		}
		if len(b.Stats().Stock) == 0 {
			t.Error("no stock readings kept")
		}
	})
}

// TestNativeBoardAppliedDuty: a record whose applied level differs from the go event of its segment is
// measurement_invalid naming the first skewed segment, and nothing is returned for it (D-17).
func TestNativeBoardAppliedDuty(t *testing.T) {
	t.Run("honest records pass", func(t *testing.T) {
		dev := fakeDevice(t, meterfake.Options{})
		if _, _, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clock.NewReal(), 1, shortPlan()); err != nil {
			t.Fatalf("run: %v", err)
		}
	})
	t.Run("skewed records", func(t *testing.T) {
		dev := fakeDevice(t, meterfake.Options{SkewRecordK: true})
		data, _, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clock.NewReal(), 1, shortPlan())
		me := meterError(t, err)
		if me.Code != CodeMeasurementInvalid || me.Detail["segment"] != 0 || !strings.Contains(me.Msg, "segment 0") {
			t.Fatalf("got %+v, want measurement_invalid naming segment 0", me)
		}
		if bytes.Contains(data, []byte(`"k":"s"`)) {
			t.Error("a sample was written for the skewed segment")
		}
	})
}

var boardIDRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*-rev[0-9]+\.[0-9]+[a-z]?$`)

// TestNativeBoardHeaderIdentity (assumption delta): the header names the board by the fixed id of the
// options and the port of the options, and never the device name, MAC or address.
func TestNativeBoardHeaderIdentity(t *testing.T) {
	dev := fakeDevice(t, meterfake.Options{Port: 2})
	data, _, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clock.NewReal(), 2, shortPlan())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	h := readBack(t, data).Header
	if !boardIDRE.MatchString(h.Board) || h.Board != nativeBoard {
		t.Errorf("board = %q", h.Board)
	}
	if h.Port != 2 || h.Seed != nil || h.SampleMS != 100 || h.ESPHome != "2026.10.1" || h.Date != "2026-11-14" {
		t.Errorf("header = %+v", h)
	}
	host, _, _ := net.SplitHostPort(dev.Addr())
	for _, secret := range []string{nativeName, nativeMAC, strings.ToLower(nativeMAC), dev.Addr(), host + ":"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("the recording holds %q", secret)
		}
	}
}

// TestNativeBoardOtherPorts: the counts of the other ports are kept in the stats for the preflight and the
// gap rule and are nowhere in the recording.
func TestNativeBoardOtherPorts(t *testing.T) {
	quiet, _, err := nativeRun(testCtx(t, 60*time.Second), t, fakeDevice(t, meterfake.Options{}), clock.NewReal(), 1, shortPlan())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	dev := fakeDevice(t, meterfake.Options{OtherPortPulsesPerS: [4]float64{0, 0, 25, 0}})
	noisy, b, err := nativeRun(testCtx(t, 60*time.Second), t, dev, clock.NewReal(), 1, shortPlan())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	rec := readBack(t, noisy)
	span := float64(rec.Samples[len(rec.Samples)-1].T-rec.Samples[0].T) / 1e6
	st := b.Stats()
	if want := 25 * span; float64(st.OtherPulses[2]) < want-2 || float64(st.OtherPulses[2]) > want+2 {
		t.Errorf("OtherPulses[2] = %d, want about %g", st.OtherPulses[2], want)
	}
	if st.OtherPulses[0] != 0 || st.OtherPulses[1] != 0 || st.OtherPulses[3] != 0 {
		t.Errorf("OtherPulses = %v: only port 3 counted", st.OtherPulses)
	}
	q := readBack(t, quiet)
	if !reflect.DeepEqual(rec.Cmds, q.Cmds) || !reflect.DeepEqual(rec.Samples, q.Samples) {
		t.Error("the other ports' pulses changed the recording")
	}
}

// TestMeterSkipsEmptyStates: a text sensor state with missing_state or an empty text is never parsed as a
// record; the next real line is the next item.
func TestMeterSkipsEmptyStates(t *testing.T) {
	const (
		kCmd, kSamples, kEvents, kInfo, kStock = 1, 2, 3, 4, 5
	)
	srv := apitest.NewServer(t, meterKey(), apitest.ServerOptions{
		Name: "x-bench", MAC: nativeMAC,
		Entities: []apiproto.Entity{
			{Kind: apiproto.KindText, Key: kCmd, ObjectID: "c", Name: meterline.EntityCommand},
			{Kind: apiproto.KindTextSensor, Key: kSamples, ObjectID: "s", Name: meterline.EntitySamples},
			{Kind: apiproto.KindTextSensor, Key: kEvents, ObjectID: "e", Name: meterline.EntityEvents},
			{Kind: apiproto.KindTextSensor, Key: kInfo, ObjectID: "i", Name: meterline.EntityInfo},
			{Kind: apiproto.KindSensor, Key: kStock, ObjectID: "f", Name: meterline.EntityStock(1)},
		},
		DeviceInfo: apiproto.DeviceInfo{Name: "x-bench", MAC: nativeMAC, ESPHomeVersion: "2026.10.1"},
	})
	ctx := testCtx(t, 30*time.Second)
	type res struct {
		m   *Meter
		err error
	}
	dialed := make(chan res, 1)
	go func() {
		m, err := DialMeter(ctx, srv.Addr(), meterKey(), clock.NewReal(), MeterOptions{})
		dialed <- res{m, err}
	}()
	var sc *apitest.ServerConn
	select {
	case sc = <-srv.Conns():
	case <-ctx.Done():
		t.Fatal("no client")
	}
	for msg := range sc.Received() {
		if msg.Type != apiproto.SubscribeStatesRequest {
			continue
		}
		info := meterline.FormatInfo(meterline.Info{Proto: 1, FW: "x", SampleMS: 100, Batch: 5, Ports: 4, MaxDuty: 2047, FSReason: "boot"})
		send := func(key uint32, text string, missing bool) {
			if err := sc.Send(apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(key, text, missing)); err != nil {
				t.Error(err)
			}
		}
		send(kSamples, "", true)
		send(kEvents, "", false)
		send(kInfo, info, false)
		break
	}
	r := <-dialed
	if r.err != nil {
		t.Fatalf("dial: %v", r.err)
	}
	defer r.m.Close()
	line := meterline.FormatSamples([]meterline.Record{{Seq: 7, T: 700000, Seg: 0, K: 5}})
	for _, s := range []struct {
		text    string
		missing bool
	}{{"", true}, {"", false}, {line, false}} {
		if err := sc.Send(apiproto.TextSensorStateResponse, apiproto.EncodeTextSensorState(kSamples, s.text, s.missing)); err != nil {
			t.Fatal(err)
		}
	}
	it, err := r.m.Next(ctx)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if it.Kind != ItemSamples || len(it.Records) != 1 || it.Records[0].Seq != 7 {
		t.Fatalf("first item = %+v, want the one real sample line", it)
	}
	_ = model.Tick
}

// TestNativeBoardIgnoresRetainedState: when a client subscribes, the board replays the last sample line and the
// last event it published, possibly those of an earlier client's session (the preflight hold of the run before,
// or the last segments of its plan). They are not this session's data: a record of segment 1999 or a go event
// that arrives before the first command of the new session must neither fail the plan nor be filed in it.
func TestNativeBoardIgnoresRetainedState(t *testing.T) {
	dev := fakeDevice(t, meterfake.Options{})
	arctic := loadFan(t, arcticPath)
	session := func(f func(ctx context.Context, b *NativeBoard)) {
		ctx := testCtx(t, 120*time.Second)
		m, err := DialMeter(ctx, dev.Addr(), meterKey(), clock.NewReal(), MeterOptions{})
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer m.Close()
		b, err := NewNativeBoard(ctx, m, NativeOptions{Port: 1, Board: nativeBoard, Date: "2026-11-14", SampleMS: 50, Batch: 10, AbortBudget: time.Second})
		if err != nil {
			t.Fatalf("board: %v", err)
		}
		f(ctx, b)
	}
	// Session 1 ends right after the preflight hold, like a refused preflight: the retained sample line holds
	// records of the hold, the retained event is the fs abort.
	session(func(ctx context.Context, b *NativeBoard) {
		if res, err := Preflight(ctx, b, PreflightOptions{Port: 1, BaseMaxRPM: arctic.MaxRPM, Tolerance: 0.3}); err != nil || !res.Pass {
			t.Fatalf("preflight: %+v %v", res, err)
		}
	})
	// Session 2 runs a plan and ends in the middle of it, so that the retained state is a plan segment's.
	session(func(ctx context.Context, b *NativeBoard) {
		if len(b.recs) != 0 || len(b.gos) != 0 || len(b.ends) != 0 {
			t.Fatalf("the replay of the earlier session was filed: %d records, %d go events, %d end events", len(b.recs), len(b.gos), len(b.ends))
		}
		var out bytes.Buffer
		if _, err := Run(ctx, b, shortPlan(), "t", &out); err != nil {
			t.Fatalf("run after an earlier session: %v", err)
		}
		if rec := readBack(t, out.Bytes()); len(rec.Cmds) != 6 || rec.Gaps != 0 {
			t.Errorf("recording: %d cmds, %d gaps", len(rec.Cmds), rec.Gaps)
		}
		if st := b.Stats(); st.Records != 240 || st.Holes != 0 {
			t.Errorf("%d records, %d holes, want exactly the 240 records of the 12 s plan", st.Records, st.Holes)
		}
	})
	// Session 3 follows a plan that was cut short.
	session(func(ctx context.Context, b *NativeBoard) {
		cut, cancel := context.WithCancel(ctx)
		go func() {
			_ = clock.NewReal().Sleep(ctx, 150*time.Millisecond)
			cancel()
		}()
		var out bytes.Buffer
		_, _ = Run(cut, b, HoldoutPlan(), "t", &out)
		_ = b.Abort("test")
	})
	session(func(ctx context.Context, b *NativeBoard) {
		var out bytes.Buffer
		if _, err := Run(ctx, b, shortPlan(), "t", &out); err != nil {
			t.Fatalf("run after a cut-short session: %v", err)
		}
	})
}
