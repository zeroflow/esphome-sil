package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/engine"
)

func faultParams(kv map[string]string) map[string]json.RawMessage {
	if kv == nil {
		return nil
	}
	return rawVals(kv)
}

func TestParseFaultSet(t *testing.T) {
	cases := []struct {
		name   string
		req    control.FaultSetRequest
		code   string
		detail string // a key that must be in the error detail
	}{
		{"port zero", control.FaultSetRequest{Port: 0, Kind: "stuck"}, "invalid_argument", "known"},
		{"port too high", control.FaultSetRequest{Port: 9, Kind: "stuck"}, "invalid_argument", "known"},
		{"no kind", control.FaultSetRequest{Port: 1}, "invalid_argument", "known"},
		{"unknown kind", control.FaultSetRequest{Port: 1, Kind: "nope"}, "unknown_fault", "known"},
		{"param on a kind without", control.FaultSetRequest{Port: 1, Kind: "stuck", Params: faultParams(map[string]string{"x": "1"})}, "unknown_key", "known"},
		{"unknown param", control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"speed": "1"})}, "unknown_key", "key"},
		{"not a number", control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"tau": `"fast"`})}, "invalid_argument", "value"},
		{"NaN", control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"tau": `"NaN"`})}, "invalid_argument", "value"},
		{"ppr not whole", control.FaultSetRequest{Port: 1, Kind: "wrong_ppr", Params: faultParams(map[string]string{"ppr": "2.5"})}, "invalid_argument", "value"},
		{"below min", control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"max_rpm": "0.05"})}, "value_out_of_range", "max"},
		{"above max", control.FaultSetRequest{Port: 1, Kind: "wrong_ppr", Params: faultParams(map[string]string{"ppr": "17"})}, "value_out_of_range", "max"},
	}
	for _, c := range cases {
		_, err := parseFaultSet(c.req, 4)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != c.code || ae.Exit != apperr.ExitFailed {
			t.Errorf("%s: err %v, want code %s with exit class 1", c.name, err, c.code)
			continue
		}
		if _, ok := ae.Detail[c.detail]; !ok {
			t.Errorf("%s: detail %v has no %q", c.name, ae.Detail, c.detail)
		}
	}
	// The known ports are named.
	if _, err := parseFaultSet(control.FaultSetRequest{Port: 9, Kind: "stuck"}, 4); err == nil || !strings.Contains(err.Error(), "1..4") {
		t.Errorf("bad port error %v does not name the known ports", err)
	}

	// Omitted params take their defaults; given ones (JSON numbers and numeric strings) win.
	op, err := parseFaultSet(control.FaultSetRequest{Port: 3, Kind: "degraded"}, 4)
	if err != nil || op.Port != 3 || op.Kind != "degraded" || op.Clear || !reflect.DeepEqual(op.Params, map[string]float64{"max_rpm": 0.7, "tau": 2}) {
		t.Errorf("defaults: %+v, %v", op, err)
	}
	op, err = parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"max_rpm": `"0.5"`, "tau": "3"})}, 4)
	if err != nil || !reflect.DeepEqual(op.Params, map[string]float64{"max_rpm": 0.5, "tau": 3}) {
		t.Errorf("given params: %+v, %v", op, err)
	}
	op, err = parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "stuck"}, 4)
	if err != nil || op.Params == nil || len(op.Params) != 0 {
		t.Errorf("stuck: %+v, %v, want an empty non-nil params map", op, err)
	}
	// The params map is new per call.
	a, _ := parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "degraded"}, 4)
	a.Params["tau"] = 9
	if b, _ := parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "degraded"}, 4); b.Params["tau"] != 2 {
		t.Error("parseFaultSet shares its params map between calls")
	}
}

// A fault set reaches the engine through applyChange, shows in status and the reply, records nothing
// in the supervisor (D-20) and leaves the other ports healthy.
func TestSetFaultShowsInStatus(t *testing.T) {
	s := fanSupervisor(t)
	ctx := context.Background()
	prevFans, prevIn := append([]engine.PortConfig(nil), s.fans...), s.inputs
	res, err := s.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "stuck"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Ports) != 1 || res.Ports[0].Port != 1 || len(res.Ports[0].Faults) != 1 || res.Ports[0].Faults[0].Kind != "stuck" ||
		len(res.Ports[0].Changed) != 1 || res.Ports[0].Changed[0] != (control.FaultChange{Kind: "stuck", Action: "set"}) {
		t.Fatalf("reply %+v", res)
	}
	raw, _ := json.Marshal(res)
	if string(raw) != `{"ports":[{"port":1,"faults":[{"kind":"stuck","params":{}}],"changed":[{"kind":"stuck","action":"set"}]}]}` {
		t.Errorf("reply JSON %s", raw)
	}
	st, err := s.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range st.Ports {
		if p.Faults == nil {
			t.Fatalf("port %d faults is nil, want []", p.Port)
		}
		if want := i == 0; (len(p.Faults) == 1) != want {
			t.Errorf("port %d faults %v", p.Port, p.Faults)
		}
	}
	if st.Ports[0].RPM != 0 || st.Ports[0].State != "stopped" {
		t.Errorf("port 1 %+v, want stopped at 0 rpm", st.Ports[0])
	}
	if !reflect.DeepEqual(prevFans, s.fans) || prevIn != s.inputs {
		t.Error("a fault set changed the supervisor's record")
	}
	// Repeating it is a no-op with an empty changed list.
	res, err = s.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "stuck"})
	if err != nil || res.Ports[0].Changed == nil || len(res.Ports[0].Changed) != 0 || len(res.Ports[0].Faults) != 1 {
		t.Errorf("repeated set: %+v, %v", res, err)
	}
	if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "nope"}); errCode(err) != "unknown_fault" {
		t.Errorf("unknown kind: %v", err)
	}
}

// A fault set in a restart gap is refused (D-21): engine_failed with detail restarting, nothing
// recorded; a shutdown still answers stopping.
func TestSetFaultInARestartGapIsRefused(t *testing.T) {
	s := fanSupervisor(t)
	s.mu.Lock()
	s.engGap = true
	s.mu.Unlock()
	s.stopEngine(s.slot)
	prevFans, prevIn := append([]engine.PortConfig(nil), s.fans...), s.inputs

	_, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: 1, Kind: "stuck"})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "engine_failed" || ae.Exit != apperr.ExitInfra || ae.Detail["restarting"] != true {
		t.Fatalf("fault set in a gap = %v, want engine_failed with restarting true", err)
	}
	if !reflect.DeepEqual(prevFans, s.fans) || prevIn != s.inputs {
		t.Error("a refused fault set changed the supervisor's record")
	}
	// Set still stands in the gap (Phase 3.1).
	if _, err := s.Set(context.Background(), control.SetRequest{Values: rawVals(map[string]string{"temperature": "31"})}); err != nil {
		t.Errorf("Set in a gap: %v", err)
	}
}

func TestSetFaultOnAStoppedEngineIsEngineFailed(t *testing.T) {
	s := fanSupervisor(t)
	s.stopEngine(s.slot)
	_, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: 1, Kind: "stuck"})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "engine_failed" || ae.Detail["restarting"] != nil {
		t.Fatalf("fault set on a dead engine = %v, want a plain engine_failed", err)
	}
}

func TestParseFaultClear(t *testing.T) {
	bad := []struct {
		name string
		req  control.FaultClearRequest
		code string
		key  string
	}{
		{"kind without a port", control.FaultClearRequest{Kind: "stuck"}, "invalid_argument", "kind"},
		{"port zero", control.FaultClearRequest{Port: intp(0)}, "invalid_argument", "known"},
		{"port too high", control.FaultClearRequest{Port: intp(9), Kind: "stuck"}, "invalid_argument", "known"},
		{"negative port", control.FaultClearRequest{Port: intp(-1)}, "invalid_argument", "known"},
		{"unknown kind", control.FaultClearRequest{Port: intp(1), Kind: "nope"}, "unknown_fault", "known"},
	}
	for _, c := range bad {
		_, _, err := parseFaultClear(c.req, 4)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != c.code || ae.Exit != apperr.ExitFailed {
			t.Errorf("%s: err %v, want code %s with exit class 1", c.name, err, c.code)
			continue
		}
		if _, ok := ae.Detail[c.key]; !ok {
			t.Errorf("%s: detail %v has no %q", c.name, ae.Detail, c.key)
		}
	}
	if _, _, err := parseFaultClear(control.FaultClearRequest{Port: intp(9)}, 4); err == nil || !strings.Contains(err.Error(), "1..4") {
		t.Errorf("bad port error %v does not name the known ports", err)
	}

	ops, covered, err := parseFaultClear(control.FaultClearRequest{Port: intp(2), Kind: "stuck"}, 4)
	if err != nil || !reflect.DeepEqual(ops, []engine.FaultOp{{Port: 2, Kind: "stuck", Clear: true}}) || !reflect.DeepEqual(covered, []int{2}) {
		t.Errorf("port and kind: %+v %v %v", ops, covered, err)
	}
	ops, covered, err = parseFaultClear(control.FaultClearRequest{Port: intp(3)}, 4)
	if err != nil || !reflect.DeepEqual(ops, []engine.FaultOp{{Port: 3, Clear: true}}) || !reflect.DeepEqual(covered, []int{3}) {
		t.Errorf("whole port: %+v %v %v", ops, covered, err)
	}
	ops, covered, err = parseFaultClear(control.FaultClearRequest{}, 4)
	want := []engine.FaultOp{{Port: 1, Clear: true}, {Port: 2, Clear: true}, {Port: 3, Clear: true}, {Port: 4, Clear: true}}
	if err != nil || !reflect.DeepEqual(ops, want) || !reflect.DeepEqual(covered, []int{1, 2, 3, 4}) {
		t.Errorf("every port: %+v %v %v", ops, covered, err)
	}
}

func changedKinds(pf control.PortFaults) []control.FaultChange { return pf.Changed }

// Clear by kind, by port and for every port answers one entry per covered port in port order, a clear
// of what is not active is a quiet success, and none of it touches the supervisor's record (D-04, D-20).
func TestClearFaultKindPortAndAll(t *testing.T) {
	s := fanSupervisor(t)
	ctx := context.Background()
	prevFans, prevIn := append([]engine.PortConfig(nil), s.fans...), s.inputs
	for _, n := range []int{1, 2} {
		if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: n, Kind: "stuck"}); err != nil {
			t.Fatal(err)
		}
	}

	res, err := s.ClearFault(ctx, control.FaultClearRequest{Port: intp(1), Kind: "stuck"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(res)
	if string(raw) != `{"ports":[{"port":1,"faults":[],"changed":[{"kind":"stuck","action":"clear"}]}]}` {
		t.Errorf("clear 1 stuck: %s", raw)
	}
	// Repeating it, a kind that is not active and a healthy port are no-ops with changed [].
	for _, r := range []control.FaultClearRequest{
		{Port: intp(1), Kind: "stuck"}, {Port: intp(1), Kind: "frozen"}, {Port: intp(1)}, {Port: intp(3)},
	} {
		res, err = s.ClearFault(ctx, r)
		if err != nil || len(res.Ports) != 1 || res.Ports[0].Changed == nil || len(res.Ports[0].Changed) != 0 || res.Ports[0].Faults == nil {
			t.Errorf("no-op clear %+v: %+v, %v", r, res, err)
		}
	}
	st, _ := s.Status(ctx)
	if len(st.Ports[1].Faults) != 1 {
		t.Fatalf("port 2 faults %v after clearing port 1, want [stuck]", st.Ports[1].Faults)
	}

	res, err = s.ClearFault(ctx, control.FaultClearRequest{Port: intp(2)})
	if err != nil || len(res.Ports) != 1 || res.Ports[0].Port != 2 ||
		!reflect.DeepEqual(changedKinds(res.Ports[0]), []control.FaultChange{{Kind: "stuck", Action: "clear"}}) {
		t.Errorf("clear port 2: %+v, %v", res, err)
	}

	if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 2, Kind: "stuck"}); err != nil {
		t.Fatal(err)
	}
	res, err = s.ClearFault(ctx, control.FaultClearRequest{})
	if err != nil || len(res.Ports) != 4 {
		t.Fatalf("clear all: %+v, %v", res, err)
	}
	for i, pf := range res.Ports {
		wantChanged := 0
		if i == 1 {
			wantChanged = 1
		}
		if pf.Port != i+1 || len(pf.Changed) != wantChanged || len(pf.Faults) != 0 {
			t.Errorf("clear all entry %d: %+v", i, pf)
		}
	}
	st, _ = s.Status(ctx)
	for _, p := range st.Ports {
		if len(p.Faults) != 0 {
			t.Errorf("port %d faults %v after clear all", p.Port, p.Faults)
		}
	}
	if !reflect.DeepEqual(prevFans, s.fans) || prevIn != s.inputs {
		t.Error("a fault clear changed the supervisor's record")
	}

	if _, err := s.ClearFault(ctx, control.FaultClearRequest{Kind: "stuck"}); errCode(err) != "invalid_argument" {
		t.Errorf("kind without a port: %v", err)
	}
	if _, err := s.ClearFault(ctx, control.FaultClearRequest{Port: intp(1), Kind: "nope"}); errCode(err) != "unknown_fault" {
		t.Errorf("unknown kind: %v", err)
	}
}

// A clear in a restart gap succeeds with no faults and no change for each covered port, because the
// restart clears every fault anyway (D-21); a shutdown still answers stopping.
func TestClearFaultInARestartGapSucceeds(t *testing.T) {
	s := fanSupervisor(t)
	s.mu.Lock()
	s.engGap = true
	s.mu.Unlock()
	s.stopEngine(s.slot)
	prevFans, prevIn := append([]engine.PortConfig(nil), s.fans...), s.inputs

	res, err := s.ClearFault(context.Background(), control.FaultClearRequest{})
	if err != nil || len(res.Ports) != 4 {
		t.Fatalf("clear all in a gap: %+v, %v", res, err)
	}
	for i, pf := range res.Ports {
		if pf.Port != i+1 || pf.Faults == nil || len(pf.Faults) != 0 || pf.Changed == nil || len(pf.Changed) != 0 {
			t.Errorf("gap entry %d: %+v", i, pf)
		}
	}
	res, err = s.ClearFault(context.Background(), control.FaultClearRequest{Port: intp(2), Kind: "stuck"})
	if err != nil || len(res.Ports) != 1 || res.Ports[0].Port != 2 || len(res.Ports[0].Faults) != 0 || len(res.Ports[0].Changed) != 0 {
		t.Errorf("clear 2 stuck in a gap: %+v, %v", res, err)
	}
	if !reflect.DeepEqual(prevFans, s.fans) || prevIn != s.inputs {
		t.Error("a clear in a gap changed the supervisor's record")
	}

	s.downOnce.Do(func() { close(s.downReq) })
	if _, err := s.ClearFault(context.Background(), control.FaultClearRequest{}); errCode(err) != "stopping" {
		t.Errorf("clear in the shutdown window: %v, want stopping", err)
	}
}

// Faults lists the catalog and one entry per port with its active faults in activation order, [] when
// healthy (D-14).
func TestFaultsListsCatalogAndActive(t *testing.T) {
	s := fanSupervisor(t)
	ctx := context.Background()
	if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 2, Kind: "stuck"}); err != nil {
		t.Fatal(err)
	}
	res, err := s.Faults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Kinds, control.NewFaultCatalog()) {
		t.Error("the catalog differs from control.NewFaultCatalog()")
	}
	if len(res.Ports) != 4 {
		t.Fatalf("ports %+v, want four", res.Ports)
	}
	for i, p := range res.Ports {
		if p.Port != i+1 || p.Faults == nil || (len(p.Faults) == 1) != (i == 1) {
			t.Errorf("port entry %d: %+v", i, p)
		}
	}
	if res.Ports[1].Faults[0].Kind != "stuck" {
		t.Errorf("port 2 faults %+v, want stuck", res.Ports[1].Faults)
	}
}
