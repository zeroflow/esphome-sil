package engine

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/events"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

func doChange(t *testing.T, e *Engine, c Change) ApplyResult {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), clock.NewReal(), guard)
	defer cancel()
	res, err := e.Do(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func changeNames(cs []model.FaultChange) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Kind+":"+c.Action)
	}
	return out
}

// A fault operation is one inbox event: the result is computed on the engine goroutine, the fault
// events come before the snapshot that shows them, and the snapshot carries a fresh copy of the list.
func TestEngineFaultOpsSetReplaceClear(t *testing.T) {
	h := newHarness(t)
	res := doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Kind: model.FaultStuck, Params: map[string]float64{}}}})
	if len(res.Faults) != 1 || res.Faults[0].Port != 2 || !slices.Equal(changeNames(res.Faults[0].Changed), []string{"stuck:set"}) {
		t.Fatalf("result %+v, want one port 2 entry with stuck:set", res)
	}
	if got := res.Faults[0].Faults; len(got) != 1 || got[0].Kind != model.FaultStuck {
		t.Fatalf("result list %v", got)
	}
	evs := h.rec.of("fault")
	if len(evs) != 1 {
		t.Fatalf("%d fault events, want 1: %+v", len(evs), evs)
	}
	ev := evs[0]
	if ev.Port != 2 || ev.ID != "stuck" || ev.Group != "mech" || ev.Action != "set" || ev.Reason != "" {
		t.Errorf("fault event %+v", ev)
	}
	if v, ok := ev.V.(map[string]float64); !ok || len(v) != 0 {
		t.Errorf("fault event v = %#v, want an empty params object", ev.V)
	}
	// A status read after Do shows the change, and only on the port that got it.
	snap := h.eng.Snapshot()
	for i, p := range snap.Ports {
		if want := i == 1; (len(p.Faults) == 1) != want {
			t.Errorf("port %d faults %v", p.Port, p.Faults)
		}
	}
	if snap.Ports[1].State != "stopped" || snap.Ports[1].RPM != 0 {
		t.Errorf("port 2 %+v, want stopped at 0 rpm", snap.Ports[1])
	}
	// Each snapshot has its own copy: a caller that edits one does not reach the engine or the next.
	snap.Ports[1].Faults[0].Params["x"] = 1
	doChange(t, h.eng, Change{})
	if _, ok := h.eng.Snapshot().Ports[1].Faults[0].Params["x"]; ok {
		t.Error("the snapshot shares its fault params with the engine")
	}

	// The same set again changes nothing and emits nothing.
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Kind: model.FaultStuck, Params: map[string]float64{}}}})
	if len(res.Faults[0].Changed) != 0 || len(h.rec.of("fault")) != 1 {
		t.Errorf("repeated set: %+v, %d events", res.Faults[0].Changed, len(h.rec.of("fault")))
	}

	// frozen replaces stuck: a clear with reason replaced, then the set.
	doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Kind: model.FaultFrozen, Params: map[string]float64{}}}})
	evs = h.rec.of("fault")
	if len(evs) != 3 {
		t.Fatalf("%d fault events after a replacement, want 3", len(evs))
	}
	if e := evs[1]; e.ID != "stuck" || e.Action != "clear" || e.Reason != "replaced" {
		t.Errorf("replacement clear event %+v", e)
	}
	if e := evs[2]; e.ID != "frozen" || e.Action != "set" || e.Reason != "" {
		t.Errorf("replacement set event %+v", e)
	}

	// Clear of an inactive kind is a no-op; a whole-port clear lists what it removed.
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Kind: model.FaultStuck, Clear: true}}})
	if len(res.Faults[0].Changed) != 0 || len(h.rec.of("fault")) != 3 {
		t.Errorf("clear of an inactive kind: %+v", res.Faults[0].Changed)
	}
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 2, Clear: true}}})
	if !slices.Equal(changeNames(res.Faults[0].Changed), []string{"frozen:clear"}) || len(res.Faults[0].Faults) != 0 {
		t.Errorf("clear all: %+v", res.Faults[0])
	}
	if got := h.eng.Snapshot().Ports[1].Faults; len(got) != 0 {
		t.Errorf("faults after clear %v", got)
	}

	// A port the engine does not have is ignored.
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 9, Kind: model.FaultStuck, Params: map[string]float64{}}}})
	if len(res.Faults) != 0 {
		t.Errorf("unknown port gave %+v", res.Faults)
	}
}

// efSet is a FaultOp that sets kind on port with the kind's default parameters.
func efSet(port int, kind string) FaultOp {
	params := map[string]float64{}
	if k, ok := model.FaultKindOf(kind); ok {
		params = k.Defaults()
	}
	return FaultOp{Port: port, Kind: kind, Params: params}
}

// efRunning spins port 1 up to speed on the harness's default fan.
func efRunning(h *harness) {
	h.t.Helper()
	h.setDuty(1, 1.0)
	h.advanceTo(8 * time.Second)
	if p := h.eng.Snapshot().Ports[0]; p.State != "running" || p.RPM < 1000 {
		h.t.Fatalf("setup: port 1 = %+v, want a running fan", p)
	}
}

// efFaultEvents returns the fault events of port (0 = every port) as "id:action[:reason]" strings.
func efFaultEvents(h *harness, port int) []string {
	var out []string
	for _, ev := range h.rec.of("fault") {
		if port != 0 && ev.Port != port {
			continue
		}
		s := ev.ID + ":" + ev.Action
		if ev.Reason != "" {
			s += ":" + ev.Reason
		}
		out = append(out, s)
	}
	return out
}

// efSeqOf returns the seq of the first event after seq `after` that satisfies pred, or 0.
func efSeqOf(evs []events.Event, after uint64, pred func(events.Event) bool) uint64 {
	for _, ev := range evs {
		if ev.Seq > after && pred(ev) {
			return ev.Seq
		}
	}
	return 0
}

// efTimeNeverDecreases checks the property the exact fault history rests on: over every fault event,
// t never decreases with seq.
func efTimeNeverDecreases(t *testing.T, h *harness) {
	t.Helper()
	var lastT int64
	var lastSeq uint64
	for _, ev := range h.rec.of("fault") {
		if ev.Seq <= lastSeq || ev.T < lastT {
			t.Errorf("fault event seq %d t %d after seq %d t %d: seq must grow and t must never decrease", ev.Seq, ev.T, lastSeq, lastT)
		}
		lastT, lastSeq = ev.T, ev.Seq
	}
}

// The events of a fault operation are on the stream before Do returns, followed by the state and
// load they produced, and the snapshot published before the reply already shows them (FAULT-08).
func TestEngineFaultEventsBeforeReply(t *testing.T) {
	h := newHarness(t)
	efRunning(h)
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultStuck)}})
	all := h.rec.all()
	var fault events.Event
	for _, ev := range all {
		if ev.K == "fault" {
			fault = ev
		}
	}
	if fault.Port != 1 || fault.ID != "stuck" || fault.Group != "mech" || fault.Action != "set" || fault.Reason != "" {
		t.Fatalf("fault event %+v, want port 1 stuck mech set", fault)
	}
	if v, ok := fault.V.(map[string]float64); !ok || len(v) != 0 {
		t.Errorf("fault event v = %#v, want an empty params object", fault.V)
	}
	if efSeqOf(all, fault.Seq, func(ev events.Event) bool { return ev.K == "state" && ev.Port == 1 && ev.V == "stopped" }) == 0 {
		t.Errorf("no state stopped event for port 1 after the fault event: %+v", all)
	}
	// No further tick: the snapshot already shows the fault, the stopped fan and its load.
	p := h.eng.Snapshot().Ports[0]
	if len(p.Faults) != 1 || p.Faults[0].Kind != model.FaultStuck || p.RPM != 0 || p.State != "stopped" {
		t.Fatalf("snapshot right after Do: %+v", p)
	}

	// frozen replaces stuck: the clear (reason replaced) first, then the set, at the same sim time.
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultFrozen)}})
	evs := h.rec.of("fault")
	if len(evs) != 3 {
		t.Fatalf("%d fault events after the replacement, want 3: %v", len(evs), efFaultEvents(h, 0))
	}
	clr, set := evs[1], evs[2]
	if clr.ID != "stuck" || clr.Action != "clear" || clr.Reason != "replaced" || set.ID != "frozen" || set.Action != "set" {
		t.Errorf("replacement events %+v then %+v", clr, set)
	}
	if clr.T != set.T || set.Seq <= clr.Seq {
		t.Errorf("replacement clear t %d seq %d, set t %d seq %d: want the same t and clear first", clr.T, clr.Seq, set.T, set.Seq)
	}

	// The same set again changes nothing.
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultFrozen)}})
	if n := len(h.rec.of("fault")); n != 3 {
		t.Errorf("a repeated set made %d fault events, want 3 in all", n)
	}

	// A whole-port clear gives one clear per active fault, in list order.
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultIntermittent)}})
	doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 1, Clear: true}}})
	got := efFaultEvents(h, 1)
	want := []string{"stuck:set", "stuck:clear:replaced", "frozen:set", "intermittent:set", "frozen:clear", "intermittent:clear"}
	if !slices.Equal(got, want) {
		t.Errorf("fault events %v, want %v", got, want)
	}
	if f := h.eng.Snapshot().Ports[0].Faults; len(f) != 0 {
		t.Errorf("faults after the clear = %#v, want none", f)
	}
	efTimeNeverDecreases(t, h)
}

// A replacement across two operations still reads clear then set: no_start then late_start.
func TestEngineFaultReplaceOrder(t *testing.T) {
	h := newHarness(t)
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultNoStart)}})
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultLateStart)}})
	want := []string{"no_start:set", "no_start:clear:replaced", "late_start:set"}
	if got := efFaultEvents(h, 1); !slices.Equal(got, want) {
		t.Fatalf("fault events %v, want %v", got, want)
	}
	efTimeNeverDecreases(t, h)
}

// After a fault operation the load event of the port carries the airflow and power the snapshot shows.
func TestEngineFaultLoadFollows(t *testing.T) {
	h := fkHarness(t) // a fan with datasheet values, so airflow and power are numbers and change with a fault
	before := h.rec.of("load")
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultStuck)}})
	loads := h.rec.of("load")
	if len(loads) <= len(before) {
		t.Fatalf("no load event after the fault operation (%d before, %d after)", len(before), len(loads))
	}
	ev := loads[len(loads)-1]
	l, ok := ev.V.(events.Load)
	if !ok || ev.Port != 1 {
		t.Fatalf("last load event %+v, want port 1 with events.Load", ev)
	}
	p := h.eng.Snapshot().Ports[0]
	if l.AirflowM3h == nil || p.AirflowM3h == nil || *l.AirflowM3h != *p.AirflowM3h {
		t.Errorf("load airflow %v, snapshot %v", l.AirflowM3h, p.AirflowM3h)
	}
	if l.PowerW == nil || p.PowerW == nil || *l.PowerW != *p.PowerW {
		t.Errorf("load power %v, snapshot %v", l.PowerW, p.PowerW)
	}
}

// A fan swap, also with the same id (a replug is a new plant), clears the port's faults with events
// before the fan event; the other ports keep theirs (FAULT-09).
func TestEngineFaultFanSwapClears(t *testing.T) {
	h := newHarness(t)
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultStuck), efSet(1, model.FaultIntermittent), efSet(2, model.FaultDegraded)}})
	replug(t, h, 1, fanlib.DefaultFan)

	want := []string{"stuck:set", "intermittent:set", "stuck:clear:fan_swap", "intermittent:clear:fan_swap"}
	if got := efFaultEvents(h, 1); !slices.Equal(got, want) {
		t.Fatalf("port 1 fault events %v, want %v", got, want)
	}
	if got := efFaultEvents(h, 2); !slices.Equal(got, []string{"degraded:set"}) {
		t.Errorf("port 2 fault events %v, want only its set", got)
	}
	all := h.rec.all()
	var lastClear uint64
	for _, ev := range all {
		if ev.K == "fault" && ev.Reason == "fan_swap" {
			lastClear = ev.Seq
		}
	}
	fan := efSeqOf(all, 0, func(ev events.Event) bool { return ev.K == "fan" && ev.Port == 1 })
	if fan == 0 || fan < lastClear {
		t.Errorf("fan event seq %d, last fan_swap clear seq %d: the clears must come before the fan event", fan, lastClear)
	}
	s := h.eng.Snapshot()
	if f := s.Ports[0].Faults; len(f) != 0 {
		t.Errorf("port 1 faults after the swap = %#v, want none", f)
	}
	if f := s.Ports[1].Faults; len(f) != 1 || f[0].Kind != model.FaultDegraded {
		t.Errorf("port 2 faults after the swap of port 1 = %v, want [degraded]", f)
	}
	efTimeNeverDecreases(t, h)
}

// efWaitStopped waits until the engine's Run has finished its stop.
func efWaitStopped(t *testing.T, h *harness) {
	t.Helper()
	waitUntil(t, "the engine to stop", func() bool {
		select {
		case <-h.eng.done:
			return true
		default:
			return false
		}
	})
}

// efExpectStopClears checks that the stop of a harness with faults on ports 1 and 2 announced one
// clear per fault in list order and left the final snapshot healthy.
func efExpectStopClears(t *testing.T, h *harness) {
	t.Helper()
	if got, want := efFaultEvents(h, 1), []string{"stuck:set", "intermittent:set", "stuck:clear:engine_stopped", "intermittent:clear:engine_stopped"}; !slices.Equal(got, want) {
		t.Errorf("port 1 fault events %v, want %v", got, want)
	}
	if got, want := efFaultEvents(h, 2), []string{"degraded:set", "degraded:clear:engine_stopped"}; !slices.Equal(got, want) {
		t.Errorf("port 2 fault events %v, want %v", got, want)
	}
	for i, p := range h.eng.Snapshot().Ports {
		if len(p.Faults) != 0 {
			t.Errorf("port %d faults in the final snapshot = %#v, want none", i+1, p.Faults)
		}
	}
	efTimeNeverDecreases(t, h)
}

// A stopping engine clears every fault with an engine_stopped event before its final snapshot.
func TestEngineFaultStoppedClears(t *testing.T) {
	h := newHarness(t)
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultStuck), efSet(1, model.FaultIntermittent), efSet(2, model.FaultDegraded)}})
	h.cancel()
	efWaitStopped(t, h)
	efExpectStopClears(t, h)
}

// An engine that dies on its own (the bus server goes away, the context is not cancelled) takes the
// same path: Run's served arm calls stopped(), so the clears are announced there too.
func TestEngineFaultStoppedClearsWhenTheBusDies(t *testing.T) {
	h := newHarness(t)
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultStuck), efSet(1, model.FaultIntermittent), efSet(2, model.FaultDegraded)}})
	if err := h.eng.srv.Close(); err != nil {
		t.Fatalf("close the bus server: %v", err)
	}
	efWaitStopped(t, h) // Run returned by itself: h.cancel was never called (its cleanup checks Run returned nil)
	efExpectStopClears(t, h)
}

// A firmware restart never touches the engine: the faults stay and the hello in-snapshot carries the
// faulted rpm (FAULT-09).
func TestEngineFaultSurvivesFirmwareReconnect(t *testing.T) {
	h := newHarness(t)
	h.setDuty(1, 0.6)
	h.advanceTo(8 * time.Second)
	if p := h.eng.Snapshot().Ports[0]; p.RPM < 500 {
		t.Fatalf("setup: port 1 at %v rpm, want it spinning at duty 0.6", p.RPM)
	}
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultStuck)}})
	before := len(h.rec.of("fault"))

	_ = h.fw.conn.Close()
	waitUntil(t, "bus_connected to drop", func() bool { return !h.eng.Snapshot().BusConnected })
	fw2 := h.dial()
	fw2.session(fullManifest())
	got := fw2.waitKinds(11)
	if got[0] != "welcome" || got[10] != "sync" {
		t.Fatalf("frame kinds on the new connection = %v", got)
	}
	f := fw2.received()[1]
	if ch, _ := f.GetStr("ch"); ch != "port1.rpm" {
		t.Fatalf("first snapshot frame is %s, want port1.rpm", f)
	}
	if v, _ := f.GetF32("v"); v != 0 {
		t.Errorf("in-snapshot port1.rpm = %v, want 0 for the stuck port", v)
	}
	waitUntil(t, "the new session", func() bool { return h.eng.Snapshot().Synced })
	if fs := h.eng.Snapshot().Ports[0].Faults; len(fs) != 1 || fs[0].Kind != model.FaultStuck {
		t.Errorf("faults after the firmware restart = %v, want [stuck]", fs)
	}
	if n := len(h.rec.of("fault")); n != before {
		t.Errorf("%d fault events after the firmware restart, want none beyond the %d before", n-before, before)
	}
}

// Snapshots share nothing with the engine or with each other: readers mutate the fault params they
// got while one goroutine keeps changing them. Run under -race. Every snapshot holds a degraded
// fault whose two params agree (tau = 1 + 10 max_rpm), so a torn or shared map shows up as a mismatch.
func TestEngineFaultSnapshotsDoNotShare(t *testing.T) {
	h := newHarness(t)
	const rounds = 300
	param := func(k int) map[string]float64 {
		m := 0.1 + float64(k%80)/100
		return map[string]float64{"max_rpm": m, "tau": 1 + 10*m}
	}
	doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 1, Kind: model.FaultDegraded, Params: param(0)}}})

	var stop atomic.Bool
	var wg sync.WaitGroup
	var bad atomic.Int64
	for r := 0; r < 3; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				fs := h.eng.Snapshot().Ports[0].Faults
				if len(fs) != 1 || fs[0].Kind != model.FaultDegraded {
					bad.Add(1)
					continue
				}
				if m, tau := fs[0].Params["max_rpm"], fs[0].Params["tau"]; tau != 1+10*m {
					bad.Add(1)
				}
				fs[0].Params["max_rpm"] = -1 // a reader scribbling on its own copy
				fs[0].Params["extra"] = 7
			}
		}()
	}
	for k := 1; k <= rounds; k++ {
		res := doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 1, Kind: model.FaultDegraded, Params: param(k)}}})
		if got := res.Faults[0].Faults[0].Params; got["tau"] != 1+10*got["max_rpm"] {
			t.Fatalf("round %d: reply params %v are not what was set", k, got)
		}
		res.Faults[0].Faults[0].Params["max_rpm"] = -1 // and on the reply's copy
	}
	stop.Store(true)
	wg.Wait()
	if n := bad.Load(); n != 0 {
		t.Errorf("%d snapshots with a missing fault or params that were not what was set", n)
	}
	last := h.eng.Snapshot().Ports[0].Faults[0].Params
	if want := param(rounds); last["max_rpm"] != want["max_rpm"] || last["tau"] != want["tau"] || len(last) != 2 {
		t.Errorf("final params %v, want %v", last, want)
	}
	efTimeNeverDecreases(t, h)
}

// efRoom is a switchable Config.FaultRoom that records every n it is asked for.
type efRoom struct {
	mu    sync.Mutex
	room  bool
	asked []int
}

func (r *efRoom) fn(n int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, n)
	return r.room
}

func (r *efRoom) set(room bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.room = room
}

func (r *efRoom) askedSoFar() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.asked)
}

// efInstallRoom puts room in the engine's config. It is called before the first Do, so the engine
// goroutine reads the field only after the channel send that carries the first change.
func efInstallRoom(h *harness, r *efRoom) { h.eng.cfg.FaultRoom = r.fn }

// efRefused runs Do for c and requires the fault_history_full refusal.
func efRefused(t *testing.T, h *harness, c Change) {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), clock.NewReal(), guard)
	defer cancel()
	res, err := h.eng.Do(ctx, c)
	if err == nil {
		t.Fatalf("Do answered %+v, want fault_history_full", res)
	}
	ae := apperr.AsError(err)
	if ae.Code != "fault_history_full" || ae.Exit != apperr.ExitFailed {
		t.Fatalf("Do answered %v (code %q, exit %d), want fault_history_full with exit class 1", err, ae.Code, ae.Exit)
	}
	if ae.Detail["max"] != events.FaultHistoryMax || ae.Detail["retention_s"] != 300.0 {
		t.Fatalf("detail %v, want max %d and retention_s 300", ae.Detail, events.FaultHistoryMax)
	}
	if len(res.Faults) != 0 {
		t.Fatalf("a refused change returned results %+v", res)
	}
}

// The safety valve of the fault history (D-19, A11): when the history has no room, a fault set or
// update is refused with fault_history_full and nothing of it is applied or emitted; clears (explicit
// and lifecycle) always pass.
func TestEngineFaultHistoryFullRefusesSet(t *testing.T) {
	h := newHarness(t)
	room := &efRoom{room: true}
	efInstallRoom(h, room)

	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultStuck)}})
	if got := room.askedSoFar(); !slices.Equal(got, []int{1}) {
		t.Fatalf("a set asked for room %v, want [1]", got)
	}

	room.set(false)
	before := len(h.rec.all())
	// A replace asks for two (its clear and its set) and is refused, with nothing applied.
	efRefused(t, h, Change{Faults: []FaultOp{efSet(1, model.FaultFrozen)}})
	if got := room.askedSoFar(); !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("a replace asked for room %v, want [1 2]", got)
	}
	efRefused(t, h, Change{Faults: []FaultOp{efSet(2, model.FaultDegraded)}})
	// A change with several sets is refused as a whole, before any of it applies; temperature too.
	temp := 33.0
	efRefused(t, h, Change{Temperature: &temp, Faults: []FaultOp{efSet(2, model.FaultStuck), efSet(3, model.FaultDegraded)}})
	if got := room.askedSoFar(); !slices.Equal(got, []int{1, 2, 1, 2}) {
		t.Fatalf("asked %v, want [1 2 1 2]", got)
	}
	if after := len(h.rec.all()); after != before {
		t.Fatalf("%d events after the refusals, %d before: a refused change must emit nothing", after, before)
	}
	snap := h.eng.Snapshot()
	if f := snap.Ports[0].Faults; len(f) != 1 || f[0].Kind != model.FaultStuck {
		t.Errorf("port 1 faults %v, want [stuck]", f)
	}
	if len(snap.Ports[1].Faults) != 0 || len(snap.Ports[2].Faults) != 0 {
		t.Errorf("refused faults landed: %v %v", snap.Ports[1].Faults, snap.Ports[2].Faults)
	}
	if snap.Env.Temperature == temp {
		t.Errorf("the temperature of a refused change was applied")
	}

	// An identical set has nothing to add: it succeeds, with no change, without asking.
	asked := len(room.askedSoFar())
	res := doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, model.FaultStuck)}})
	if len(res.Faults) != 1 || len(res.Faults[0].Changed) != 0 || len(room.askedSoFar()) != asked {
		t.Errorf("identical set: %+v, asked %v; want no change and no question", res.Faults, room.askedSoFar())
	}

	// An explicit clear passes without asking and is announced.
	res = doChange(t, h.eng, Change{Faults: []FaultOp{{Port: 1, Kind: model.FaultStuck, Clear: true}}})
	if len(res.Faults) != 1 || !slices.Equal(changeNames(res.Faults[0].Changed), []string{"stuck:clear"}) || len(room.askedSoFar()) != asked {
		t.Errorf("clear: %+v, asked %v", res.Faults, room.askedSoFar())
	}
	if got := efFaultEvents(h, 1); !slices.Equal(got, []string{"stuck:set", "stuck:clear"}) {
		t.Errorf("port 1 fault events %v", got)
	}

	// A fan swap and the engine's stop emit their clears with no room.
	room.set(true)
	doChange(t, h.eng, Change{Faults: []FaultOp{efSet(2, model.FaultStuck), efSet(3, model.FaultDegraded)}})
	room.set(false)
	replug(t, h, 2, fanlib.DefaultFan)
	if got := efFaultEvents(h, 2); !slices.Equal(got, []string{"stuck:set", "stuck:clear:fan_swap"}) {
		t.Errorf("port 2 fault events %v, want the fan_swap clear", got)
	}
	h.cancel()
	efWaitStopped(t, h)
	if got := efFaultEvents(h, 3); !slices.Equal(got, []string{"degraded:set", "degraded:clear:engine_stopped"}) {
		t.Errorf("port 3 fault events %v, want the engine_stopped clear", got)
	}
	efTimeNeverDecreases(t, h)
}

// Without a FaultRoom every set goes through (tests and engines without a broker).
func TestEngineFaultNilRoomAlwaysAccepts(t *testing.T) {
	h := newHarness(t)
	for _, k := range []string{model.FaultStuck, model.FaultFrozen, model.FaultDegraded} {
		res := doChange(t, h.eng, Change{Faults: []FaultOp{efSet(1, k)}})
		if len(res.Faults) != 1 || len(res.Faults[0].Changed) == 0 {
			t.Fatalf("set %s: %+v", k, res.Faults)
		}
	}
}
