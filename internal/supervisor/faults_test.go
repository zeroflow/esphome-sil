package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/engine"
	"github.com/zeroflow/esphome-sil/internal/model"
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

// faultNum renders v as the shortest JSON number that parses back to exactly v.
func faultNum(v float64) json.RawMessage {
	return json.RawMessage(strconv.FormatFloat(v, 'f', -1, 64))
}

// faultPost posts body to the handler's path and returns the HTTP status and the decoded JSON object.
func faultPost(t *testing.T, base, path, body string) (int, map[string]any) {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), realClock, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("POST %s answered %d with %q, want one JSON object", path, res.StatusCode, raw)
	}
	return res.StatusCode, m
}

// faultsOf reads the faults of every port from the engine, as the status shows them.
func faultsOf(t *testing.T, s *supervisor) [][]control.Fault {
	t.Helper()
	var out [][]control.Fault
	for _, p := range s.currentEngine().Snapshot().Ports {
		out = append(out, control.NewFaults(p.Faults))
	}
	return out
}

func errorBodyOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	e, ok := m["error"].(map[string]any)
	if !ok {
		t.Fatalf("answer %v has no error object", m)
	}
	return e
}

// The slice end to end: a fault set and a refused one travel the JSON row, the supervisor and the real
// engine and come back with the registered code, and status shows exactly what was applied.
func TestFaultAPIEndToEnd(t *testing.T) {
	s := watchSup(t)
	srv := httptest.NewServer(control.NewHandler(s))
	t.Cleanup(srv.Close)

	status, m := faultPost(t, srv.URL, "/api/v1/faults/set", `{"port":1,"kind":"stuck"}`)
	if status != 200 {
		t.Fatalf("set stuck answered %d %v", status, m)
	}
	ports, _ := m["ports"].([]any)
	if len(ports) != 1 {
		t.Fatalf("set stuck reply %v, want one port entry", m)
	}
	changed, _ := ports[0].(map[string]any)["changed"].([]any)
	if len(changed) != 1 || !reflect.DeepEqual(changed[0], map[string]any{"kind": "stuck", "action": "set"}) {
		t.Fatalf("set stuck changed %v, want [{stuck set}]", changed)
	}
	statusFaults := func() any {
		st := getJSON(t, srv.URL+"/api/v1/status")
		return st["ports"].([]any)[0].(map[string]any)["faults"]
	}
	want := []any{map[string]any{"kind": "stuck", "params": map[string]any{}}}
	if got := statusFaults(); !reflect.DeepEqual(got, want) {
		t.Fatalf("status faults %v, want %v", got, want)
	}

	for _, c := range []struct{ body, code string }{
		{`{"port":1,"kind":"nope"}`, "unknown_fault"},
		{`{"port":1,"kind":"degraded","params":{"tau":"11"}}`, "value_out_of_range"},
		{`{"port":1,"kind":"degraded","params":{"tau":"abc"}}`, "invalid_argument"},
		{`{"port":1,"kind":"stuck","params":{"x":"1"}}`, "unknown_key"},
		{`{"port":7,"kind":"stuck"}`, "invalid_argument"},
	} {
		status, m := faultPost(t, srv.URL, "/api/v1/faults/set", c.body)
		if status != http.StatusBadRequest || errorBodyOf(t, m)["code"] != c.code {
			t.Errorf("POST set %s = %d %v, want 400 %s", c.body, status, m, c.code)
		}
		if got := statusFaults(); !reflect.DeepEqual(got, want) {
			t.Errorf("a refused set %s changed status faults to %v", c.body, got)
		}
	}

	cat := getJSON(t, srv.URL+"/api/v1/faults")
	if kinds, _ := cat["kinds"].([]any); len(kinds) != 9 {
		t.Fatalf("GET faults lists %d kinds, want 9", len(kinds))
	}

	status, m = faultPost(t, srv.URL, "/api/v1/faults/clear", ``)
	if status != 200 {
		t.Fatalf("clear with an empty body answered %d %v", status, m)
	}
	if got := statusFaults(); !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("status faults %v after clear all, want []", got)
	}
}

// Every refusal of the first truth answers its registered code with exit class 1 and the detail keys
// an agent branches on, and leaves every port healthy.
func TestSetFaultValidation(t *testing.T) {
	s := fanSupervisor(t)
	ctx := context.Background()
	numberCases := []string{`"abc"`, `"0x1"`, `"NaN"`, `"Inf"`, `"-Inf"`, `1e999`, `""`, `"1e999"`, `null`, `true`, `[1]`, `{}`}
	type vcase struct {
		name string
		req  control.FaultSetRequest
		code string
		keys []string
	}
	cases := []vcase{
		{"unknown kind", control.FaultSetRequest{Port: 1, Kind: "nope"}, "unknown_fault", []string{"kind", "known"}},
		{"missing kind", control.FaultSetRequest{Port: 1}, "invalid_argument", []string{"known"}},
		{"port zero", control.FaultSetRequest{Port: 0, Kind: "stuck"}, "invalid_argument", []string{"port", "known"}},
		{"negative port", control.FaultSetRequest{Port: -3, Kind: "stuck"}, "invalid_argument", []string{"port", "known"}},
		{"port above the count", control.FaultSetRequest{Port: 5, Kind: "stuck"}, "invalid_argument", []string{"port", "known"}},
		{"param on a param-less kind", control.FaultSetRequest{Port: 1, Kind: "stuck", Params: faultParams(map[string]string{"x": "1"})}, "unknown_key", []string{"kind", "key", "known"}},
		{"unknown param", control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"speed": "1"})}, "unknown_key", []string{"kind", "key", "known"}},
		{"ppr not whole in range", control.FaultSetRequest{Port: 1, Kind: "wrong_ppr", Params: faultParams(map[string]string{"ppr": "2.5"})}, "invalid_argument", []string{"kind", "key", "value"}},
		{"ppr not whole and out of range", control.FaultSetRequest{Port: 1, Kind: "wrong_ppr", Params: faultParams(map[string]string{"ppr": "17.5"})}, "invalid_argument", []string{"kind", "key", "value"}},
		{"whole ppr out of range", control.FaultSetRequest{Port: 1, Kind: "wrong_ppr", Params: faultParams(map[string]string{"ppr": "0"})}, "value_out_of_range", []string{"kind", "key", "value", "min", "max"}},
		{"float out of range", control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"tau": "11"})}, "value_out_of_range", []string{"kind", "key", "value", "min", "max"}},
	}
	for _, v := range numberCases {
		cases = append(cases, vcase{"tau " + v, control.FaultSetRequest{Port: 1, Kind: "degraded", Params: map[string]json.RawMessage{"tau": json.RawMessage(v)}}, "invalid_argument", []string{"kind", "key", "value"}})
	}
	cases = append(cases, vcase{"tau empty raw", control.FaultSetRequest{Port: 1, Kind: "degraded", Params: map[string]json.RawMessage{"tau": nil}}, "invalid_argument", []string{"kind", "key", "value"}})

	for _, c := range cases {
		_, err := s.SetFault(ctx, c.req)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != c.code || ae.Exit != apperr.ExitFailed {
			t.Errorf("%s: err %v, want code %s with exit class 1", c.name, err, c.code)
			continue
		}
		for _, k := range c.keys {
			if _, ok := ae.Detail[k]; !ok {
				t.Errorf("%s: detail %v has no %q", c.name, ae.Detail, k)
			}
		}
		for i, fs := range faultsOf(t, s) {
			if len(fs) != 0 {
				t.Errorf("%s: refused request left faults %v on port %d", c.name, fs, i+1)
			}
		}
	}

	// The details name what the caller needs to correct the request.
	_, err := parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "nope"}, 4)
	if known, _ := apperr.AsError(err).Detail["known"].([]string); !reflect.DeepEqual(known, faultKindNames()) || len(known) != len(model.FaultKinds) {
		t.Errorf("unknown_fault known = %v, want every kind in table order", apperr.AsError(err).Detail["known"])
	}
	_, err = parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "stuck", Params: faultParams(map[string]string{"x": "1"})}, 4)
	if known, ok := apperr.AsError(err).Detail["known"].([]string); !ok || known == nil || len(known) != 0 {
		t.Errorf("unknown_key on a param-less kind: known = %#v, want an empty list", apperr.AsError(err).Detail["known"])
	}
	_, err = parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"x": "1"})}, 4)
	if known, _ := apperr.AsError(err).Detail["known"].([]string); !reflect.DeepEqual(known, []string{"max_rpm", "tau"}) {
		t.Errorf("unknown_key on degraded: known = %v, want [max_rpm tau]", apperr.AsError(err).Detail["known"])
	}
	_, err = parseFaultSet(control.FaultSetRequest{Port: 6, Kind: "stuck"}, 4)
	if d := apperr.AsError(err).Detail; d["port"] != 6 || !strings.Contains(fmt.Sprint(d["known"]), "1..4") {
		t.Errorf("bad port detail %v, want port 6 and the known ports 1..4", d)
	}
	_, err = parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"tau": "11"})}, 4)
	if d := apperr.AsError(err).Detail; d["kind"] != "degraded" || d["key"] != "tau" || d["value"] != 11.0 || d["min"] != 1.0 || d["max"] != 10.0 {
		t.Errorf("value_out_of_range detail %v", d)
	}

	// Ordering: keys are validated in sorted order, so the first error never depends on map order.
	for i := 0; i < 40; i++ {
		_, err := parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{
			"zzz": "1", "tau": `"abc"`, "max_rpm": "5", "aaa": "1",
		})}, 4)
		if ae := apperr.AsError(err); ae == nil || ae.Code != "unknown_key" || ae.Detail["key"] != "aaa" {
			t.Fatalf("round %d: first error %v, want unknown_key for aaa (sorted order)", i, err)
		}
		_, err = parseFaultSet(control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{
			"tau": `"abc"`, "max_rpm": "5",
		})}, 4)
		if ae := apperr.AsError(err); ae == nil || ae.Code != "value_out_of_range" || ae.Detail["key"] != "max_rpm" {
			t.Fatalf("round %d: first error %v, want value_out_of_range for max_rpm (sorted order)", i, err)
		}
	}
}

// FAULT-06: every param of every kind is accepted exactly at its min and at its max and refused one
// representable step outside, built from model.FaultKinds so a changed row keeps its boundaries tested.
func TestSetFaultBoundaries(t *testing.T) {
	check := func(t *testing.T, kind string, p model.FaultParam, raw json.RawMessage, wantCode string, wantVal float64) {
		t.Helper()
		req := control.FaultSetRequest{Port: 1, Kind: kind, Params: map[string]json.RawMessage{p.Name: raw}}
		op, err := parseFaultSet(req, 4)
		if wantCode == "" {
			if err != nil || op.Params[p.Name] != wantVal {
				t.Errorf("%s.%s=%s: %+v, %v, want accepted as %v", kind, p.Name, raw, op.Params, err, wantVal)
			}
			return
		}
		ae := apperr.AsError(err)
		if ae == nil || ae.Code != wantCode || ae.Exit != apperr.ExitFailed {
			t.Errorf("%s.%s=%s: %v, want %s with exit class 1", kind, p.Name, raw, err, wantCode)
			return
		}
		if wantCode == "value_out_of_range" && (ae.Detail["min"] != p.Min || ae.Detail["max"] != p.Max || ae.Detail["key"] != p.Name) {
			t.Errorf("%s.%s=%s: detail %v, want min %v max %v", kind, p.Name, raw, ae.Detail, p.Min, p.Max)
		}
	}
	params := 0
	for _, k := range model.FaultKinds {
		for _, p := range k.Params {
			params++
			for _, v := range []float64{p.Min, p.Max} {
				check(t, k.Kind, p, faultNum(v), "", v)
				check(t, k.Kind, p, json.RawMessage(`"`+string(faultNum(v))+`"`), "", v)
			}
			below, above := math.Nextafter(p.Min, math.Inf(-1)), math.Nextafter(p.Max, math.Inf(1))
			if !p.Integer {
				check(t, k.Kind, p, faultNum(below), "value_out_of_range", 0)
				check(t, k.Kind, p, faultNum(above), "value_out_of_range", 0)
				continue
			}
			// An Integer param: one whole step outside is out of range; a fraction or a float step is
			// not a whole number, which the parser checks before the range.
			check(t, k.Kind, p, faultNum(p.Min-1), "value_out_of_range", 0)
			check(t, k.Kind, p, faultNum(p.Max+1), "value_out_of_range", 0)
			for _, v := range []float64{p.Min + 0.5, below, above, p.Max + 0.5} {
				check(t, k.Kind, p, faultNum(v), "invalid_argument", 0)
			}
		}
	}
	if params == 0 {
		t.Fatal("no kind has a parameter: the boundary table is empty")
	}
	// The values the plan names, as typed.
	degr, _ := model.FaultKindOf("degraded")
	mr, _ := degr.Param("max_rpm")
	for _, c := range []struct {
		raw  string
		code string
	}{{"0.1", ""}, {"1", ""}, {"0.0999", "value_out_of_range"}, {"1.0001", "value_out_of_range"}} {
		want := 0.0
		if c.code == "" {
			want, _ = strconv.ParseFloat(c.raw, 64)
		}
		check(t, "degraded", mr, json.RawMessage(c.raw), c.code, want)
	}
	// An accepted boundary also applies, through the real engine.
	s := fanSupervisor(t)
	if _, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: 1, Kind: "wrong_ppr", Params: faultParams(map[string]string{"ppr": "16"})}); err != nil {
		t.Errorf("wrong_ppr ppr=16 through the engine: %v", err)
	}
	if _, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"max_rpm": "0.1", "tau": "10"})}); err != nil {
		t.Errorf("degraded at its minimum and maximum through the engine: %v", err)
	}
}

// set sends one fault set on port 1 and checks the reply equals the engine's faults of the port (D-16).
func faultSetStep(t *testing.T, s *supervisor, kind string, kv map[string]string) control.PortFaults {
	t.Helper()
	res, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: 1, Kind: kind, Params: faultParams(kv)})
	if err != nil || len(res.Ports) != 1 {
		t.Fatalf("set %s %v: %+v, %v", kind, kv, res, err)
	}
	if want := faultsOf(t, s)[0]; !reflect.DeepEqual(res.Ports[0].Faults, want) {
		t.Fatalf("set %s: reply faults %v differ from the engine's %v", kind, res.Ports[0].Faults, want)
	}
	if res.Ports[0].Changed == nil {
		t.Fatalf("set %s: changed is nil, want [] when nothing changed", kind)
	}
	return res.Ports[0]
}

func faultKinds(fs []control.Fault) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return out
}

func TestSetFaultRules(t *testing.T) {
	s := fanSupervisor(t)
	step := func(kind string, kv map[string]string, wantChanged []control.FaultChange, wantKinds []string) control.PortFaults {
		t.Helper()
		pf := faultSetStep(t, s, kind, kv)
		if !reflect.DeepEqual(pf.Changed, wantChanged) {
			t.Errorf("set %s %v: changed %v, want %v", kind, kv, pf.Changed, wantChanged)
		}
		if got := faultKinds(pf.Faults); !reflect.DeepEqual(got, wantKinds) {
			t.Errorf("set %s %v: faults %v, want %v", kind, kv, got, wantKinds)
		}
		return pf
	}
	ch := func(kind, action string) control.FaultChange { return control.FaultChange{Kind: kind, Action: action} }

	step("stuck", nil, []control.FaultChange{ch("stuck", "set")}, []string{"stuck"})
	step("stuck", nil, []control.FaultChange{}, []string{"stuck"})
	step("frozen", nil, []control.FaultChange{ch("stuck", "replaced"), ch("frozen", "set")}, []string{"frozen"})
	step("degraded", map[string]string{"max_rpm": "0.5"}, []control.FaultChange{ch("frozen", "replaced"), ch("degraded", "set")}, []string{"degraded"})
	// Identical parameters are a no-op, including a param spelled as a numeric string.
	step("degraded", map[string]string{"max_rpm": `"0.5"`}, []control.FaultChange{}, []string{"degraded"})
	pf := step("degraded", map[string]string{"max_rpm": "0.6"}, []control.FaultChange{ch("degraded", "update")}, []string{"degraded"})
	if p := pf.Faults[0].Params; p["max_rpm"] != 0.6 || p["tau"] != 2 {
		t.Errorf("update params %v, want max_rpm 0.6 and the default tau 2", p)
	}
	// Omitted params take their defaults, they do not keep the previous values (D-08).
	step("degraded", map[string]string{"max_rpm": "0.6", "tau": "5"}, []control.FaultChange{ch("degraded", "update")}, []string{"degraded"})
	pf = step("degraded", nil, []control.FaultChange{ch("degraded", "update")}, []string{"degraded"})
	if p := pf.Faults[0].Params; p["max_rpm"] != 0.7 || p["tau"] != 2 {
		t.Errorf("params after a set without params %v, want the defaults 0.7 and 2", p)
	}
	// A tach fault joins the mech fault, in activation order, and an update keeps the place (D-03).
	pf = step("intermittent", nil, []control.FaultChange{ch("intermittent", "set")}, []string{"degraded", "intermittent"})
	if p := pf.Faults[1].Params; p["loss"] != 0.3 {
		t.Errorf("intermittent params %v, want the default loss 0.3", p)
	}
	pf = step("degraded", map[string]string{"max_rpm": "0.8"}, []control.FaultChange{ch("degraded", "update")}, []string{"degraded", "intermittent"})
	if pf.Faults[0].Params["max_rpm"] != 0.8 {
		t.Errorf("updated degraded params %v", pf.Faults[0].Params)
	}
	// A plug fault is a third group, and a second tach fault replaces the first.
	step("unplugged", nil, []control.FaultChange{ch("unplugged", "set")}, []string{"degraded", "intermittent", "unplugged"})
	step("tach_dead", nil, []control.FaultChange{ch("intermittent", "replaced"), ch("tach_dead", "set")}, []string{"degraded", "unplugged", "tach_dead"})
	// The other ports stay healthy throughout.
	for i, fs := range faultsOf(t, s)[1:] {
		if len(fs) != 0 {
			t.Errorf("port %d faults %v, want none", i+2, fs)
		}
	}
}

// The fault events of the same sequence: a replacement is a clear with reason replaced followed by a
// set, an update is one update event, and neither an identical set nor a refused request emits anything.
func TestSetFaultEvents(t *testing.T) {
	s := watchSup(t)
	w := startWatch(t, s, "fault")
	if snap := w.next(t); snap["k"] != "snapshot" {
		t.Fatalf("first line %v, want the snapshot", snap)
	}
	ctx := context.Background()
	mustSet := func(kind string, kv map[string]string) {
		t.Helper()
		if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: kind, Params: faultParams(kv)}); err != nil {
			t.Fatalf("set %s: %v", kind, err)
		}
	}
	expect := func(want ...string) {
		t.Helper()
		for _, w2 := range want {
			ev := w.next(t)
			got := fmt.Sprintf("%v:%v", ev["id"], ev["action"])
			if r, ok := ev["reason"]; ok {
				got += ":" + fmt.Sprint(r)
			}
			if ev["k"] != "fault" || ev["port"] != 1.0 || got != w2 {
				t.Fatalf("event %v = %s, want fault %s on port 1", ev, got, w2)
			}
		}
	}

	mustSet("stuck", nil)
	expect("stuck:set")
	mustSet("stuck", nil) // identical: nothing
	if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "nope"}); errCode(err) != "unknown_fault" {
		t.Fatalf("refused set: %v", err)
	}
	if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "degraded", Params: faultParams(map[string]string{"tau": "11"})}); errCode(err) != "value_out_of_range" {
		t.Fatalf("refused set: %v", err)
	}
	mustSet("frozen", nil)
	expect("stuck:clear:replaced", "frozen:set")
	mustSet("degraded", map[string]string{"max_rpm": "0.5"})
	expect("frozen:clear:replaced", "degraded:set")
	mustSet("degraded", map[string]string{"max_rpm": "0.5"}) // identical: nothing
	mustSet("degraded", map[string]string{"max_rpm": "0.6"})
	expect("degraded:update")
	// Clears of what is not active emit nothing either; the sentinel clear shows no event was queued.
	for _, r := range []control.FaultClearRequest{{Port: intp(1), Kind: "stuck"}, {Port: intp(1), Kind: "frozen"}} {
		if _, err := s.ClearFault(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ClearFault(ctx, control.FaultClearRequest{Port: intp(1), Kind: "degraded"}); err != nil {
		t.Fatal(err)
	}
	expect("degraded:clear")
	if _, err := s.ClearFault(ctx, control.FaultClearRequest{}); err != nil { // healthy instance: nothing
		t.Fatal(err)
	}
	mustSet("stuck", nil)
	expect("stuck:set")
}

// The clear forms: by kind, by whole port (activation order), for every port (port order) and the
// refusals, none of which touches an unrelated port.
func TestClearFaultForms(t *testing.T) {
	s := fanSupervisor(t)
	ctx := context.Background()
	set := func(port int, kind string) {
		t.Helper()
		if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: port, Kind: kind}); err != nil {
			t.Fatalf("set %d %s: %v", port, kind, err)
		}
	}
	clear := func(r control.FaultClearRequest) control.FaultResult {
		t.Helper()
		res, err := s.ClearFault(ctx, r)
		if err != nil {
			t.Fatalf("clear %+v: %v", r, err)
		}
		for _, pf := range res.Ports {
			if pf.Faults == nil || pf.Changed == nil {
				t.Fatalf("clear %+v: nil list in %+v", r, pf)
			}
		}
		return res
	}
	ch := func(kind string) control.FaultChange { return control.FaultChange{Kind: kind, Action: "clear"} }

	// A kind that is not active, on a healthy port.
	if res := clear(control.FaultClearRequest{Port: intp(1), Kind: "stuck"}); len(res.Ports) != 1 || len(res.Ports[0].Changed) != 0 {
		t.Errorf("clear of an inactive kind: %+v", res)
	}
	// By kind: only that one goes, the other of the port stays.
	set(1, "degraded")
	set(1, "tach_dead")
	res := clear(control.FaultClearRequest{Port: intp(1), Kind: "degraded"})
	if !reflect.DeepEqual(res.Ports[0].Changed, []control.FaultChange{ch("degraded")}) || !reflect.DeepEqual(faultKinds(res.Ports[0].Faults), []string{"tach_dead"}) {
		t.Errorf("clear 1 degraded: %+v", res)
	}
	// A whole port with two faults: two clears in list order.
	set(1, "degraded")
	res = clear(control.FaultClearRequest{Port: intp(1)})
	if !reflect.DeepEqual(res.Ports[0].Changed, []control.FaultChange{ch("tach_dead"), ch("degraded")}) || len(res.Ports[0].Faults) != 0 {
		t.Errorf("clear port 1: %+v, want the clears in activation order", res)
	}
	// Every port: faults on 1 and 3, four entries in port order.
	set(3, "stuck")
	set(1, "frozen")
	set(1, "tach_dead")
	res = clear(control.FaultClearRequest{})
	if len(res.Ports) != 4 {
		t.Fatalf("clear all: %+v, want four entries", res)
	}
	wantChanged := [][]control.FaultChange{{ch("frozen"), ch("tach_dead")}, {}, {ch("stuck")}, {}}
	for i, pf := range res.Ports {
		if pf.Port != i+1 || !reflect.DeepEqual(pf.Changed, wantChanged[i]) || len(pf.Faults) != 0 {
			t.Errorf("clear all entry %d: %+v, want changed %v", i, pf, wantChanged[i])
		}
	}
	// Clearing every port of a healthy instance is a quiet success.
	res = clear(control.FaultClearRequest{})
	for _, pf := range res.Ports {
		if len(pf.Changed) != 0 {
			t.Errorf("clear all on a healthy instance: %+v", pf)
		}
	}
	// Refusals change nothing.
	set(2, "stuck")
	for _, c := range []struct {
		r    control.FaultClearRequest
		code string
	}{
		{control.FaultClearRequest{Kind: "stuck"}, "invalid_argument"},
		{control.FaultClearRequest{Port: intp(1), Kind: "nope"}, "unknown_fault"},
		{control.FaultClearRequest{Port: intp(9)}, "invalid_argument"},
		{control.FaultClearRequest{Port: intp(0), Kind: "stuck"}, "invalid_argument"},
		{control.FaultClearRequest{Port: intp(-1)}, "invalid_argument"},
	} {
		_, err := s.ClearFault(ctx, c.r)
		if ae := apperr.AsError(err); ae == nil || ae.Code != c.code || ae.Exit != apperr.ExitFailed {
			t.Errorf("clear %+v: %v, want %s with exit class 1", c.r, err, c.code)
		}
	}
	if got := faultsOf(t, s); len(got[1]) != 1 {
		t.Errorf("faults after refused clears %v, want stuck still on port 2", got)
	}
}

// The catalog is the table, field by field, and the active faults of a port come in activation order.
func TestFaultsList(t *testing.T) {
	s := fanSupervisor(t)
	ctx := context.Background()
	for _, k := range []string{"degraded", "unplugged", "tach_dead"} {
		if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 3, Kind: k}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := s.Faults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Kinds) != 9 || len(res.Kinds) != len(model.FaultKinds) {
		t.Fatalf("catalog has %d kinds, want the nine of the table", len(res.Kinds))
	}
	for i, k := range model.FaultKinds {
		got := res.Kinds[i]
		if got.Kind != k.Kind || got.Label != k.Label || got.Group != k.Group || got.Description != k.Description || got.Params == nil || len(got.Params) != len(k.Params) {
			t.Errorf("catalog row %d = %+v, want the table row %+v", i, got, k)
			continue
		}
		for j, p := range k.Params {
			if want := (control.FaultParamInfo{Name: p.Name, Default: p.Default, Min: p.Min, Max: p.Max, Integer: p.Integer}); got.Params[j] != want {
				t.Errorf("catalog %s param %d = %+v, want %+v", k.Kind, j, got.Params[j], want)
			}
		}
	}
	if len(res.Ports) != 4 {
		t.Fatalf("ports %+v, want one entry per port", res.Ports)
	}
	for i, p := range res.Ports {
		want := []string{}
		if i == 2 {
			want = []string{"degraded", "unplugged", "tach_dead"}
		}
		if p.Port != i+1 || p.Faults == nil || !reflect.DeepEqual(faultKinds(p.Faults), want) {
			t.Errorf("port entry %d = %+v, want faults %v", i, p, want)
		}
	}
}

// D-21: in a restart gap a set is refused with engine_failed and restarting true and a clear succeeds
// with nothing to clear; neither records anything (D-20); a shutdown wins over the gap and answers
// stopping, for both.
func TestFaultGapAndStopping(t *testing.T) {
	s := fanSupervisor(t)
	ctx := context.Background()
	s.mu.Lock()
	s.engGap = true
	s.mu.Unlock()
	s.stopEngine(s.slot)
	prevFans, prevIn := append([]engine.PortConfig(nil), s.fans...), s.inputs

	_, err := s.SetFault(ctx, control.FaultSetRequest{Port: 2, Kind: "stuck"})
	ae := apperr.AsError(err)
	if ae == nil || ae.Code != "engine_failed" || ae.Exit != apperr.ExitInfra || ae.Detail["restarting"] != true {
		t.Fatalf("fault set in a gap = %v, want engine_failed (exit 2) with restarting true", err)
	}
	res, err := s.ClearFault(ctx, control.FaultClearRequest{Port: intp(2)})
	if err != nil || len(res.Ports) != 1 || res.Ports[0].Port != 2 || len(res.Ports[0].Faults) != 0 || len(res.Ports[0].Changed) != 0 {
		t.Fatalf("fault clear in a gap = %+v, %v, want success with empty lists", res, err)
	}
	if !reflect.DeepEqual(prevFans, s.fans) || prevIn != s.inputs {
		t.Error("a fault operation in a gap changed the supervisor's record")
	}
	// A validation failure is still answered first in the gap: the request is wrong, not the instance.
	if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 2, Kind: "nope"}); errCode(err) != "unknown_fault" {
		t.Errorf("refused set in a gap: %v, want unknown_fault", err)
	}

	s.downOnce.Do(func() { close(s.downReq) })
	if _, err := s.SetFault(ctx, control.FaultSetRequest{Port: 2, Kind: "stuck"}); errCode(err) != "stopping" {
		t.Errorf("fault set in the shutdown window = %v, want stopping", err)
	}
	if _, err := s.ClearFault(ctx, control.FaultClearRequest{}); errCode(err) != "stopping" {
		t.Errorf("fault clear in the shutdown window = %v, want stopping", err)
	}
	if !reflect.DeepEqual(prevFans, s.fans) || prevIn != s.inputs {
		t.Error("a fault operation in the shutdown window changed the supervisor's record")
	}
}

// Fault sets and clears, Sets and a SimRestart run together: nothing hangs, no fault operation records
// anything, and the record equals the engine at the end. A fault set may meet the gap and answer
// engine_failed with restarting true; a clear and a Set always succeed. Run under -race.
func TestFaultRaceWithSetAndSimRestart(t *testing.T) {
	s := fanSupervisor(t)
	s.inputs = engine.Env{Temperature: DefaultTemperature, Humidity: DefaultHumidity}
	t.Cleanup(func() {
		s.mu.Lock()
		sl := s.slot
		s.mu.Unlock()
		s.stopEngine(sl)
	})
	const rounds, restarts = 40, 15
	kinds := []string{"stuck", "frozen", "degraded", "tach_dead", "wrong_ppr", "intermittent", "unplugged"}

	bad := make(chan string, 4*rounds*3+rounds*4+restarts)
	var wg sync.WaitGroup
	for port := 1; port <= 4; port++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				_, err := s.SetFault(context.Background(), control.FaultSetRequest{Port: port, Kind: kinds[(port+i)%len(kinds)]})
				if ae := apperr.AsError(err); err != nil && (ae == nil || ae.Code != "engine_failed" || ae.Detail["restarting"] != true) {
					bad <- fmt.Sprintf("SetFault port %d round %d answered %v", port, i, err)
				}
				req := control.FaultClearRequest{Port: intp(port)}
				if i%3 == 0 {
					req.Kind = kinds[(port+i)%len(kinds)]
				}
				if _, err := s.ClearFault(context.Background(), req); err != nil {
					bad <- fmt.Sprintf("ClearFault port %d round %d answered %v", port, i, err)
				}
				if i%10 == 9 {
					if _, err := s.ClearFault(context.Background(), control.FaultClearRequest{}); err != nil {
						bad <- fmt.Sprintf("ClearFault all round %d answered %v", i, err)
					}
				}
			}
		}()
	}
	for g := 0; g < 2; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				fan := "alpha-fan"
				if i%2 == 0 {
					fan = "beta-fan"
				}
				vals := map[string]string{"temperature": fmt.Sprint(20 + (g*rounds+i)%20), fmt.Sprintf("port%d.fan", g+1): `"` + fan + `"`}
				if _, err := s.Set(context.Background(), control.SetRequest{Values: rawVals(vals)}); err != nil {
					bad <- fmt.Sprintf("Set %d/%d answered %v, want nil", g, i, err)
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < restarts; i++ {
			if _, err := s.SimRestart(context.Background(), control.SimRestartRequest{}); errCode(err) != "firmware_not_running" {
				bad <- fmt.Sprintf("SimRestart %d answered %v, want firmware_not_running", i, err)
			}
		}
	}()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	if _, ok := raceWait(done); !ok {
		t.Fatal("fault operations, Sets and SimRestart did not finish within 5 s: something hangs")
	}
	close(bad)
	for msg := range bad {
		t.Error(msg)
	}

	s.inMu.Lock()
	defer s.inMu.Unlock()
	snap := s.currentEngine().Snapshot()
	if snap.Env != s.inputs {
		t.Fatalf("engine env %+v, record %+v: they must be equal after quiescence", snap.Env, s.inputs)
	}
	if len(snap.Ports) != len(s.fans) {
		t.Fatalf("engine has %d ports, record %d", len(snap.Ports), len(s.fans))
	}
	for i := range s.fans {
		if snap.Ports[i].Fan != s.fans[i].FanID {
			t.Errorf("port %d: engine fan %q, record %q", i+1, snap.Ports[i].Fan, s.fans[i].FanID)
		}
	}
}
