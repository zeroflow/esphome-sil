package supervisor

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/engine"
	"github.com/zeroflow/esphome-sil/internal/events"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
)

// lcStuck sets stuck on port 1 and fails the test when it does not apply.
func lcStuck(t *testing.T, s *supervisor) {
	t.Helper()
	res, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: 1, Kind: "stuck"})
	if err != nil {
		t.Fatalf("set stuck on port 1: %v", err)
	}
	if len(res.Ports) != 1 || len(res.Ports[0].Faults) != 1 {
		t.Fatalf("set stuck reply %+v", res)
	}
}

// lcFaultsOf reads the faults of port 1 from status and requires a list, never null.
func lcFaultsOf(t *testing.T, s *supervisor) []control.Fault {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), realClock, 5*time.Second)
	defer cancel()
	st, err := s.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Ports) == 0 {
		t.Fatal("status has no ports")
	}
	if st.Ports[0].Faults == nil {
		t.Fatal("status port 1 faults is nil, want a list")
	}
	return st.Ports[0].Faults
}

// lcSnapshotFaults is the faults list of port 1 in a watch snapshot line.
func lcSnapshotFaults(t *testing.T, snap map[string]any) []any {
	t.Helper()
	if snap["k"] != "snapshot" {
		t.Fatalf("first line %v, want the snapshot", snap)
	}
	ports, _ := snap["ports"].([]any)
	if len(ports) == 0 {
		t.Fatalf("snapshot has no ports: %v", snap)
	}
	p, _ := ports[0].(map[string]any)
	fs, ok := p["faults"].([]any)
	if !ok {
		t.Fatalf("snapshot port 1 faults = %#v, want a list", p["faults"])
	}
	return fs
}

// lcRestart runs SimRestart in the background. The cleanup is registered before any failure point
// (LIFO: it runs before watchSup's): a failing run must not leave SimRestart blocked on the manual
// clock nor the engine it installs running, so the shutdown request aborts the gap sleep and the
// resync wait and whatever engine is in the slot is stopped (a stopped engine stays a no-op).
func lcRestart(t *testing.T, s *supervisor, gapS float64, release <-chan struct{}) <-chan error {
	t.Helper()
	errc := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if release != nil {
			<-release
		}
		_, err := s.SimRestart(context.Background(), control.SimRestartRequest{GapS: gapS})
		errc <- err
	}()
	t.Cleanup(func() {
		s.downOnce.Do(func() { close(s.downReq) })
		if _, ok := raceWait(finished); !ok {
			t.Error("SimRestart did not return after the shutdown request")
			return
		}
		s.mu.Lock()
		cur := s.slot
		s.mu.Unlock()
		s.stopEngine(cur)
	})
	return errc
}

// A simulator restart announces the clear of every fault (reason engine_stopped) before `sim
// restarted`; status in the gap and after it shows no faults, and the new engine starts healthy
// (FAULT-09, the end-to-end check of the lifecycle slice).
func TestFaultLifecycleSimRestartClears(t *testing.T) {
	s := watchSup(t)
	lcStuck(t, s)
	old := s.slot
	w := startWatch(t, s, "fault", "sim")
	if fs := lcSnapshotFaults(t, w.next(t)); len(fs) != 1 {
		t.Fatalf("snapshot faults %v, want [stuck]", fs)
	}
	errc := lcRestart(t, s, 2, nil)

	clr := w.next(t)
	if clr["k"] != "fault" || clr["port"] != float64(1) || clr["id"] != "stuck" || clr["action"] != "clear" || clr["reason"] != "engine_stopped" {
		t.Fatalf("line %v, want the stuck clear of port 1 with reason engine_stopped", clr)
	}
	tm := realClock.NewTimer(5 * time.Second)
	defer tm.Stop()
	select {
	case <-old.done:
	case <-tm.C():
		t.Fatal("the old engine did not stop")
	}
	if fs := lcFaultsOf(t, s); len(fs) != 0 {
		t.Fatalf("status in the restart gap shows faults %v", fs)
	}
	// BlockUntil waits for the gap sleep: the old engine's ticker is gone with its done channel.
	s.clk.(*clock.Manual).BlockUntil(1)
	s.clk.(*clock.Manual).Advance(2 * time.Second)
	if next := w.next(t); next["k"] != "sim" || next["v"] != "restarted" {
		t.Fatalf("line %v, want sim restarted right after the clear", next)
	}
	select {
	case err := <-errc:
		if apperr.AsError(err).Code != "firmware_not_running" {
			t.Fatalf("SimRestart returned %v, want firmware_not_running (no firmware)", err)
		}
	case <-tm.C():
		t.Fatal("SimRestart did not return")
	}
	if fs := lcFaultsOf(t, s); len(fs) != 0 {
		t.Fatalf("status after the restart shows faults %v, want a healthy new engine", fs)
	}
	if p := s.currentEngine().Snapshot().Ports[0]; len(p.Faults) != 0 || p.RPM != 0 {
		t.Fatalf("new engine port 1 %+v, want healthy", p)
	}
}

// lcFold is the per-segment fault state of a watch stream, folded from its set and clear lines.
type lcFold map[string]bool

func (f lcFold) apply(line map[string]any) {
	if line["k"] != "fault" {
		return
	}
	key := fmt.Sprintf("%v/%v", line["port"], line["id"])
	switch line["action"] {
	case "set":
		f[key] = true
	case "clear":
		delete(f, key)
	}
}

// A fault set that races a sim restart either lands on the old engine, which then announces its clear
// before `sim restarted`, or on the new one, or is refused as restarting; no fault survives into the
// engine that follows and no call hangs (D-20, D-21).
func TestFaultLifecycleSetDuringSimRestart(t *testing.T) {
	s := watchSup(t)
	// Every SimRestart installs a new engine: stop the one that is current at the end.
	t.Cleanup(func() {
		s.mu.Lock()
		sl := s.slot
		s.mu.Unlock()
		s.stopEngine(sl)
	})
	w := startWatch(t, s, "fault", "sim")
	if fs := lcSnapshotFaults(t, w.next(t)); len(fs) != 0 {
		t.Fatalf("snapshot faults %v, want none", fs)
	}
	segment := lcFold{} // faults on the engine the stream is in now
	var onOld, onNew, refused int

	for round := 0; round < 10; round++ {
		release := make(chan struct{})
		restartErr := lcRestart(t, s, 0, release)
		setErr := make(chan error, 1)
		setDone := make(chan struct{})
		go func() {
			defer close(setDone)
			<-release
			// Spread the set over the restart: from before it to after the new engine is in the slot.
			_ = realClock.Sleep(context.Background(), time.Duration(round%5)*150*time.Microsecond)
			_, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: 1, Kind: "stuck"})
			setErr <- err
		}()
		close(release)

		if _, ok := raceWait(setDone); !ok {
			t.Fatalf("round %d: SetFault did not return", round)
		}
		err := <-setErr
		if err != nil {
			ae := apperr.AsError(err)
			if !(ae.Code == "engine_failed" && ae.Detail["restarting"] == true) && ae.Code != "stopping" {
				t.Fatalf("round %d: SetFault answered %v, want nil, engine_failed restarting or stopping", round, err)
			}
		}
		select {
		case rerr := <-restartErr:
			if apperr.AsError(rerr).Code != "firmware_not_running" {
				t.Fatalf("round %d: SimRestart answered %v, want firmware_not_running", round, rerr)
			}
		case <-realClock.NewTimer(5 * time.Second).C():
			t.Fatalf("round %d: SimRestart did not return", round)
		}

		// Read the stream up to the restart line and to this round's set, when it applied.
		sawRestart, sawSet, setAfterRestart := false, false, false
		for !sawRestart || (err == nil && !sawSet) {
			line := w.next(t)
			switch {
			case line["k"] == "sim" && line["v"] == "restarted":
				if len(segment) != 0 {
					t.Fatalf("round %d: faults %v still active at the sim restarted line; each must be cleared before it", round, segment)
				}
				sawRestart = true
			case line["k"] == "fault" && line["action"] == "set":
				sawSet, setAfterRestart = true, sawRestart
				segment.apply(line)
			default:
				segment.apply(line)
				if line["k"] == "fault" && line["reason"] != "engine_stopped" {
					t.Fatalf("round %d: unexpected fault line %v", round, line)
				}
			}
		}
		if err != nil && sawSet {
			t.Fatalf("round %d: SetFault failed with %v yet a set line is on the stream", round, err)
		}

		want := err == nil && setAfterRestart
		switch {
		case err != nil:
			refused++
		case want:
			onNew++
		default:
			onOld++
		}
		got := lcFaultsOf(t, s)
		if (len(got) == 1) != want || len(got) > 1 {
			t.Fatalf("round %d: status faults %v, want stuck exactly when the set landed on the new engine (%v)", round, got, want)
		}
		// Reset port 1 between rounds with a whole-port clear through the engine.
		ctx, cancel := clock.WithTimeout(context.Background(), realClock, 5*time.Second)
		if _, derr := s.currentEngine().Do(ctx, engine.Change{Faults: []engine.FaultOp{{Port: 1, Clear: true}}}); derr != nil {
			cancel()
			t.Fatalf("round %d: reset: %v", round, derr)
		}
		cancel()
		if want {
			clr := w.next(t)
			if clr["k"] != "fault" || clr["action"] != "clear" {
				t.Fatalf("round %d: line %v, want the reset clear", round, clr)
			}
			segment.apply(clr)
		}
		if len(segment) != 0 {
			t.Fatalf("round %d: faults %v active after the reset", round, segment)
		}
	}
	t.Logf("10 rounds: %d sets landed on the old engine, %d on the new one, %d refused", onOld, onNew, refused)
}

// A fan swap, also to the same fan id, clears the port's faults with an event before the fan event;
// the Set reply is the usual one and status shows no faults.
func TestFaultLifecycleFanSwapClears(t *testing.T) {
	s := watchSup(t)
	lcStuck(t, s)
	w := startWatch(t, s, "fault", "fan")
	if fs := lcSnapshotFaults(t, w.next(t)); len(fs) != 1 {
		t.Fatalf("snapshot faults %v, want [stuck]", fs)
	}
	res, err := s.Set(context.Background(), control.SetRequest{Values: map[string]json.RawMessage{
		"port1.fan": json.RawMessage(`"` + fanlib.DefaultFan + `"`),
	}})
	if err != nil {
		t.Fatalf("set port1.fan to the same id: %v", err)
	}
	if len(res.Applied) != 1 {
		t.Fatalf("Set reply %+v, want one applied value", res)
	}
	clr := w.next(t)
	if clr["k"] != "fault" || clr["port"] != float64(1) || clr["id"] != "stuck" || clr["action"] != "clear" || clr["reason"] != "fan_swap" {
		t.Fatalf("line %v, want the stuck clear with reason fan_swap", clr)
	}
	if fan := w.next(t); fan["k"] != "fan" || fan["port"] != float64(1) || fan["seq"].(float64) <= clr["seq"].(float64) {
		t.Fatalf("line %v, want the fan event after the clear", fan)
	}
	if fs := lcFaultsOf(t, s); len(fs) != 0 {
		t.Fatalf("status after the swap shows faults %v", fs)
	}
}

// `sil down` clears every fault with an event (reason engine_stopped) before the stopped line.
func TestFaultLifecycleDownClears(t *testing.T) {
	s := watchSup(t)
	lcStuck(t, s)
	w := startWatch(t, s, "fault")
	if fs := lcSnapshotFaults(t, w.next(t)); len(fs) != 1 {
		t.Fatalf("snapshot faults %v, want [stuck]", fs)
	}
	s.shutdown()
	clr := heldNext(t, w)
	if clr["k"] != "fault" || clr["port"] != float64(1) || clr["id"] != "stuck" || clr["action"] != "clear" || clr["reason"] != "engine_stopped" {
		t.Fatalf("line %v, want the stuck clear with reason engine_stopped", clr)
	}
	if stopped := heldNext(t, w); stopped["k"] != "stopped" {
		t.Fatalf("line %v, want stopped after the clear", stopped)
	}
	if err := <-w.done; err != nil {
		t.Fatalf("Watch returned %v after the stop, want nil", err)
	}
}

// lcHistory reads the history of window seconds and requires non-nil lists.
func lcHistory(t *testing.T, s *supervisor, window float64) control.HistoryResult {
	t.Helper()
	res, err := s.History(context.Background(), control.HistoryRequest{WindowS: window})
	if err != nil {
		t.Fatalf("history %v s: %v", window, err)
	}
	if res.Samples == nil || res.Faults == nil || res.FaultsAtStart == nil {
		t.Fatalf("history lists must never be nil: %+v", res)
	}
	return res
}

// lcEventIDs is "port/kind/action[/reason]" of each fault event.
func lcEventIDs(evs []events.Event) []string {
	out := []string{}
	for _, ev := range evs {
		id := fmt.Sprintf("%d/%s/%s", ev.Port, ev.ID, ev.Action)
		if ev.Reason != "" {
			id += "/" + ev.Reason
		}
		out = append(out, id)
	}
	return out
}

func lcSameList(got []string, want ...string) bool {
	if len(want) == 0 {
		return len(got) == 0
	}
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// The thinnest path of D-19: SetFault -> engine -> broker -> History -> JSON. After a stuck on port
// 1 and 70 s of sim time, the 60 s window has the set at its start (faults_at_start) and the 300 s
// window has it as an event; faults_from is the window start of each.
func TestFaultLifecycleHistoryResult(t *testing.T) {
	s := watchSup(t)
	lcStuck(t, s)
	for i := 0; i < 70; i++ {
		advanceSim(t, s, time.Second)
	}

	r60 := lcHistory(t, s, 60)
	if r60.T == 0 || len(r60.Samples) == 0 {
		t.Fatalf("history has no samples: %+v", r60)
	}
	if got := lcEventIDs(r60.Faults); !lcSameList(got) {
		t.Errorf("window 60: faults %v, want none (the set is before the window)", got)
	}
	if got := lcEventIDs(r60.FaultsAtStart); !lcSameList(got, "1/stuck/set") {
		t.Errorf("window 60: faults_at_start %v, want the stuck set", got)
	}
	if want := r60.T - 60*1_000_000; r60.FaultsFrom != want {
		t.Errorf("window 60: faults_from %d, want the newest sample t minus 60 s = %d", r60.FaultsFrom, want)
	}

	r300 := lcHistory(t, s, 300)
	if got := lcEventIDs(r300.Faults); !lcSameList(got, "1/stuck/set") {
		t.Errorf("window 300: faults %v, want the stuck set", got)
	}
	if got := lcEventIDs(r300.FaultsAtStart); !lcSameList(got) {
		t.Errorf("window 300: faults_at_start %v, want none", got)
	}
	if want := r300.T - 300*1_000_000; r300.FaultsFrom != want {
		t.Errorf("window 300: faults_from %d, want %d", r300.FaultsFrom, want)
	}
	if r300.Seq < r300.Faults[0].Seq {
		t.Errorf("history seq %d is below the seq %d of an event in it", r300.Seq, r300.Faults[0].Seq)
	}

	raw, err := json.Marshal(r300)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if fs, ok := back["faults"].([]any); !ok || len(fs) != 1 {
		t.Errorf("json faults = %#v, want an array of one event", back["faults"])
	}
	if fs, ok := back["faults_at_start"].([]any); !ok || len(fs) != 0 {
		t.Errorf("json faults_at_start = %#v, want []", back["faults_at_start"])
	}
	if _, ok := back["faults_from"].(float64); !ok {
		t.Errorf("json faults_from = %#v, want a number", back["faults_from"])
	}
}

// A simulator restart's engine_stopped clears are in the history: a reloaded page draws the interval
// closed and nothing open after it (FAULT-09 with D-19).
func TestFaultLifecycleHistoryClosesIntervals(t *testing.T) {
	s := watchSup(t)
	lcStuck(t, s)
	advanceSim(t, s, time.Second)
	w := startWatch(t, s, "fault", "sim")
	w.next(t) // snapshot
	errc := lcRestart(t, s, 2, nil)
	if clr := w.next(t); clr["k"] != "fault" || clr["action"] != "clear" || clr["reason"] != "engine_stopped" {
		t.Fatalf("line %v, want the stuck clear with reason engine_stopped", clr)
	}
	s.clk.(*clock.Manual).BlockUntil(1)
	s.clk.(*clock.Manual).Advance(2 * time.Second)
	if next := w.next(t); next["k"] != "sim" || next["v"] != "restarted" {
		t.Fatalf("line %v, want sim restarted", next)
	}
	select {
	case err := <-errc:
		if apperr.AsError(err).Code != "firmware_not_running" {
			t.Fatalf("SimRestart returned %v, want firmware_not_running", err)
		}
	case <-realClock.NewTimer(5 * time.Second).C():
		t.Fatal("SimRestart did not return")
	}

	res := lcHistory(t, s, 300)
	if got := lcEventIDs(res.Faults); !lcSameList(got, "1/stuck/set", "1/stuck/clear/engine_stopped") {
		t.Fatalf("faults %v, want the set and its engine_stopped clear", got)
	}
	if got := lcEventIDs(res.FaultsAtStart); !lcSameList(got) {
		t.Fatalf("faults_at_start %v, want none", got)
	}
}

// The broker keeps fault events at least as long as the longest window the API serves, or a reload
// could miss marks the live page drew.
func TestHistoryRetentionCoversTheAPI(t *testing.T) {
	if events.FaultRetention < control.MaxHistoryWindow {
		t.Fatalf("events.FaultRetention %v is below control.MaxHistoryWindow %v", events.FaultRetention, control.MaxHistoryWindow)
	}
}

// lcInstallRoom restarts the engine of s with a FaultRoom that answers room.Load(), the way a later
// engine of a SimRestart would take the config.
func lcInstallRoom(t *testing.T, s *supervisor, room *atomic.Bool) {
	t.Helper()
	s.stopEngine(s.slot)
	s.inMu.Lock()
	s.engCfg.FaultRoom = func(int) bool { return room.Load() }
	sl, err := s.startEngine()
	if err != nil {
		s.inMu.Unlock()
		t.Fatal(err)
	}
	s.slot = sl
	s.inMu.Unlock()
	t.Cleanup(func() { s.stopEngine(sl) })
}

// A fault set is refused with fault_history_full (exit class 1) when the history has no room and the
// fault list stays as it was; a clear still works (clears never ask for room).
func TestFaultLifecycleHistoryFull(t *testing.T) {
	s := watchSup(t)
	var room atomic.Bool
	room.Store(true)
	lcInstallRoom(t, s, &room)

	lcStuck(t, s)
	room.Store(false)
	_, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: 1, Kind: "frozen"})
	if err == nil {
		t.Fatal("SetFault frozen succeeded with no room in the history")
	}
	ae := apperr.AsError(err)
	if ae.Code != "fault_history_full" || ae.Exit != apperr.ExitFailed {
		t.Fatalf("SetFault answered %v (code %q, exit %d), want fault_history_full with exit class 1", err, ae.Code, ae.Exit)
	}
	faults := lcFaultsOf(t, s)
	if len(faults) != 1 || faults[0].Kind != "stuck" {
		t.Fatalf("status faults %v after the refusal, want [stuck]", faults)
	}

	port := 1
	res, err := s.ClearFault(context.Background(), control.FaultClearRequest{Port: &port, Kind: "stuck"})
	if err != nil {
		t.Fatalf("ClearFault with no room: %v", err)
	}
	if len(res.Ports) != 1 || len(res.Ports[0].Changed) != 1 || res.Ports[0].Changed[0] != (control.FaultChange{Kind: "stuck", Action: "clear"}) {
		t.Fatalf("ClearFault reply %+v, want changed [stuck clear]", res)
	}
	if faults := lcFaultsOf(t, s); len(faults) != 0 {
		t.Fatalf("status faults %v after the clear, want none", faults)
	}
}
