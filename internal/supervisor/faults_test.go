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
