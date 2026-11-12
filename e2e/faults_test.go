//go:build sil_e2e

package e2e

import (
	"context"
	"math"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/clock"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// firmwareFanSpeed reads the firmware's `Fan n Speed` sensor through the native API; ok is false while
// the sensor has no state yet.
func firmwareFanSpeed(t *testing.T, env *Env, port int, key string, fan string) (float64, bool) {
	t.Helper()
	out, code := env.APIClient(t, port, key, "info")
	if code != 0 {
		t.Fatalf("api info: exit %d: %v", code, out)
	}
	v, ok := jget(out, "states", fan).(float64)
	return v, ok
}

// TestFaultStuckTracer is the tracer of phase 5: `sil fault set 1 stuck` goes from the CLI through the
// control row, the supervisor's apply path, the engine inbox and the model overlay to the real
// firmware, which reads 0 rpm on Fan 1 at a duty that spun it at 1300 rpm. The fault shows in status
// and as a fault event, and an unknown kind is refused with unknown_fault.
func TestFaultStuckTracer(t *testing.T) {
	const name = "e2e-fault"
	env := newEnv(t)
	env.Extra = append(env.Extra, "SIL_FAN_DIR="+filepath.Join(repoRoot(t), "testdata", "fans-v2"))
	up := env.Up(t, name, "--fan", "load-test")
	apiPort, key := modelAPI(t, up)
	modelSetFan(t, env, apiPort, key, 1, 60)
	st := env.WaitStatus(t, name, 20*time.Second, func(st map[string]any) bool {
		return math.Abs(tracerPortValue(st, 0, "rpm")-1300) <= 2
	})
	t.Logf("before: port 1 rpm %v, state %v, faults %v", jget(st, "ports", 0, "rpm"), jget(st, "ports", 0, "state"), jget(st, "ports", 0, "faults"))
	for i := 0; i < 4; i++ {
		faults, ok := jget(st, "ports", i, "faults").([]any)
		if !ok || len(faults) != 0 {
			t.Fatalf("healthy port %d faults = %v, want []", i+1, jget(st, "ports", i, "faults"))
		}
	}
	// The firmware sees the running fan first, so a 0 later is the fault and not a missing state.
	spin := pollUntil(t, 20*time.Second, func() bool {
		v, ok := firmwareFanSpeed(t, env, apiPort, key, "Fan 1 Speed")
		return ok && v > 1000
	})
	if !spin {
		t.Fatal("the firmware's Fan 1 Speed never read above 1000 before the fault")
	}

	w := watchStart(t, env, "watch", "--kind", "fault,state", "-i", name)
	w.until(t, 10*time.Second, "the watch snapshot", func(m map[string]any) bool { return m["k"] == "snapshot" })

	out, code, stderr := env.Sil(t, "fault", "set", "1", "stuck", "-i", name)
	if code != 0 {
		t.Fatalf("sil fault set 1 stuck: exit %d: %v\nstderr: %s", code, out, stderr)
	}
	want := map[string]any{"ports": []any{map[string]any{
		"port":    float64(1),
		"faults":  []any{map[string]any{"kind": "stuck", "params": map[string]any{}}},
		"changed": []any{map[string]any{"kind": "stuck", "action": "set"}},
	}}}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("sil fault set 1 stuck printed %v, want %v", out, want)
	}

	// The reply was computed in the same inbox event: a status read right after shows the change.
	st = env.Status(t, name)
	t.Logf("after: port 1 rpm %v, state %v, faults %v", jget(st, "ports", 0, "rpm"), jget(st, "ports", 0, "state"), jget(st, "ports", 0, "faults"))
	if got := jget(st, "ports", 0, "faults"); !reflect.DeepEqual(got, []any{map[string]any{"kind": "stuck", "params": map[string]any{}}}) {
		t.Errorf("port 1 faults = %v, want [stuck {}]", got)
	}
	if rpm := tracerPortValue(st, 0, "rpm"); rpm != 0 {
		t.Errorf("port 1 rpm = %v right after the set, want 0 (the shaft drops in one step)", rpm)
	}
	if s := modelPortState(st, 0); s != "stopped" {
		t.Errorf("port 1 state = %q, want stopped", s)
	}
	for i := 1; i < 4; i++ {
		if faults, ok := jget(st, "ports", i, "faults").([]any); !ok || len(faults) != 0 {
			t.Errorf("port %d faults = %v, want []", i+1, jget(st, "ports", i, "faults"))
		}
	}

	// The event stream: one fault event, then the state change it caused.
	ev, _ := w.until(t, 5*time.Second, "the fault event", func(m map[string]any) bool { return m["k"] == "fault" })
	if ev["port"] != float64(1) || ev["id"] != "stuck" || ev["group"] != "mech" || ev["action"] != "set" || !reflect.DeepEqual(ev["v"], map[string]any{}) {
		t.Errorf("fault event %v, want port 1 id stuck group mech action set v {}", ev)
	}
	if _, has := ev["reason"]; has {
		t.Errorf("fault event %v carries a reason for a change the client asked for", ev)
	}
	w.until(t, 5*time.Second, "the state stopped event", func(m map[string]any) bool {
		return m["k"] == "state" && m["port"] == float64(1) && m["v"] == "stopped"
	})

	// The real firmware reads the blocked rotor within its next 1 s window (budget 20 s).
	var last float64
	seen := pollUntil(t, 20*time.Second, func() bool {
		v, ok := firmwareFanSpeed(t, env, apiPort, key, "Fan 1 Speed")
		last = v
		return ok && v == 0
	})
	if !seen {
		t.Fatalf("the firmware's Fan 1 Speed is still %v, want 0 after the stuck fault", last)
	}
	t.Logf("observed sequence: fault set 1 stuck -> fault event + state stopped -> status rpm 0 -> firmware Fan 1 Speed 0 (duty unchanged at 0.60)")

	// An unknown kind is refused.
	out, code, _ = env.Sil(t, "fault", "set", "1", "nope", "-i", name)
	if code != 1 || jget(out, "error", "code") != "unknown_fault" {
		t.Errorf("sil fault set 1 nope: exit %d, %v, want exit 1 with unknown_fault", code, out)
	}
	out, code, _ = env.Sil(t, "fault", "set", "9", "stuck", "-i", name)
	if code != 1 || jget(out, "error", "code") != "invalid_argument" {
		t.Errorf("sil fault set 9 stuck: exit %d, %v, want exit 1 with invalid_argument", code, out)
	}

	// Clear: the same path back. The reply, the event, the shaft restarting through the fan's normal
	// start logic (D-12) and the firmware's Fan 1 Speed coming back.
	out, code, stderr = env.Sil(t, "fault", "clear", "1", "stuck", "-i", name)
	if code != 0 {
		t.Fatalf("sil fault clear 1 stuck: exit %d: %v\nstderr: %s", code, out, stderr)
	}
	wantClear := map[string]any{"ports": []any{map[string]any{
		"port":    float64(1),
		"faults":  []any{},
		"changed": []any{map[string]any{"kind": "stuck", "action": "clear"}},
	}}}
	if !reflect.DeepEqual(out, wantClear) {
		t.Fatalf("sil fault clear 1 stuck printed %v, want %v", out, wantClear)
	}
	ev, _ = w.until(t, 5*time.Second, "the fault clear event", func(m map[string]any) bool { return m["k"] == "fault" })
	if ev["port"] != float64(1) || ev["id"] != "stuck" || ev["group"] != "mech" || ev["action"] != "clear" {
		t.Errorf("fault event %v, want port 1 id stuck group mech action clear", ev)
	}
	if _, has := ev["reason"]; has {
		t.Errorf("fault event %v carries a reason for a clear the client asked for", ev)
	}
	st = env.WaitStatus(t, name, 20*time.Second, func(st map[string]any) bool {
		return math.Abs(tracerPortValue(st, 0, "rpm")-1300) <= 2
	})
	if faults, ok := jget(st, "ports", 0, "faults").([]any); !ok || len(faults) != 0 {
		t.Errorf("port 1 faults = %v after the clear, want []", jget(st, "ports", 0, "faults"))
	}
	t.Logf("after clear: port 1 rpm %v, state %v", jget(st, "ports", 0, "rpm"), jget(st, "ports", 0, "state"))
	last = 0
	back := pollUntil(t, 20*time.Second, func() bool {
		v, ok := firmwareFanSpeed(t, env, apiPort, key, "Fan 1 Speed")
		last = v
		return ok && v > 1200
	})
	if !back {
		t.Fatalf("the firmware's Fan 1 Speed is %v, want above 1200 after the clear", last)
	}
	t.Logf("observed sequence: fault clear 1 stuck -> fault clear event -> status rpm 1300 -> firmware Fan 1 Speed %v", last)

	// A second clear is a quiet success: changed [] and no further fault line on the stream.
	out, code, stderr = env.Sil(t, "fault", "clear", "1", "stuck", "-i", name)
	if code != 0 {
		t.Fatalf("second sil fault clear 1 stuck: exit %d: %v\nstderr: %s", code, out, stderr)
	}
	wantNoop := map[string]any{"ports": []any{map[string]any{"port": float64(1), "faults": []any{}, "changed": []any{}}}}
	if !reflect.DeepEqual(out, wantNoop) {
		t.Errorf("second sil fault clear 1 stuck printed %v, want %v", out, wantNoop)
	}
	quiet := sysClock.Now() + 2*time.Second
	for left := quiet - sysClock.Now(); left > 0; left = quiet - sysClock.Now() {
		m, ok := w.nextOrTimeout(t, left)
		if ok && m["k"] == "fault" {
			t.Fatalf("a no-op clear produced the fault line %v", m)
		}
	}
	t.Logf("observed: repeated clear exits 0 with changed [] and no fault event within 2 s")

	// List: the catalog is the table, the active faults are per port.
	if _, code, stderr = env.Sil(t, "fault", "set", "1", "stuck", "-i", name); code != 0 {
		t.Fatalf("second sil fault set 1 stuck: exit %d\nstderr: %s", code, stderr)
	}
	out, code, stderr = env.Sil(t, "fault", "list", "-i", name)
	if code != 0 {
		t.Fatalf("sil fault list: exit %d: %v\nstderr: %s", code, out, stderr)
	}
	kinds, _ := out["kinds"].([]any)
	if len(kinds) != len(model.FaultKinds) {
		t.Fatalf("sil fault list has %d kinds, want %d: %v", len(kinds), len(model.FaultKinds), kinds)
	}
	for i, k := range model.FaultKinds {
		row, _ := kinds[i].(map[string]any)
		params := make([]any, 0, len(k.Params))
		for _, p := range k.Params {
			params = append(params, map[string]any{"name": p.Name, "default": p.Default, "min": p.Min, "max": p.Max, "integer": p.Integer})
		}
		want := map[string]any{"kind": k.Kind, "label": k.Label, "group": k.Group, "description": k.Description, "params": params}
		if !reflect.DeepEqual(row, want) {
			t.Errorf("catalog row %d = %v, want %v", i, row, want)
		}
	}
	ports, _ := out["ports"].([]any)
	if len(ports) != 4 {
		t.Fatalf("sil fault list has %d ports, want 4: %v", len(ports), ports)
	}
	for i := range ports {
		want := []any{}
		if i == 0 {
			want = []any{map[string]any{"kind": "stuck", "params": map[string]any{}}}
		}
		if jget(out, "ports", i, "port") != float64(i+1) || !reflect.DeepEqual(jget(out, "ports", i, "faults"), want) {
			t.Errorf("sil fault list port entry %d = %v, want port %d faults %v", i, ports[i], i+1, want)
		}
	}
	t.Logf("observed: fault list printed %d kinds in table order and port 1 stuck, the other ports healthy", len(kinds))

	// Port clear leaves the other ports alone.
	if _, code, stderr = env.Sil(t, "fault", "set", "2", "stuck", "-i", name); code != 0 {
		t.Fatalf("sil fault set 2 stuck: exit %d\nstderr: %s", code, stderr)
	}
	out, code, stderr = env.Sil(t, "fault", "clear", "1", "-i", name)
	if code != 0 {
		t.Fatalf("sil fault clear 1: exit %d: %v\nstderr: %s", code, out, stderr)
	}
	if !reflect.DeepEqual(out, wantClear) {
		t.Errorf("sil fault clear 1 printed %v, want %v", out, wantClear)
	}
	st = env.Status(t, name)
	if f1, f2 := jget(st, "ports", 0, "faults"), jget(st, "ports", 1, "faults"); len(f1.([]any)) != 0 || len(f2.([]any)) != 1 {
		t.Errorf("after clear 1: port 1 faults %v, port 2 faults %v, want [] and [stuck]", f1, f2)
	}

	// Clear-all answers one entry per port in port order and leaves every port healthy.
	out, code, stderr = env.Sil(t, "fault", "clear", "-i", name)
	if code != 0 {
		t.Fatalf("sil fault clear: exit %d: %v\nstderr: %s", code, out, stderr)
	}
	all, _ := out["ports"].([]any)
	if len(all) != 4 {
		t.Fatalf("sil fault clear printed %d entries, want 4: %v", len(all), out)
	}
	for i := range all {
		wantChanged := []any{}
		if i == 1 {
			wantChanged = []any{map[string]any{"kind": "stuck", "action": "clear"}}
		}
		if jget(out, "ports", i, "port") != float64(i+1) || !reflect.DeepEqual(jget(out, "ports", i, "faults"), []any{}) ||
			!reflect.DeepEqual(jget(out, "ports", i, "changed"), wantChanged) {
			t.Errorf("sil fault clear entry %d = %v, want port %d, faults [], changed %v", i, all[i], i+1, wantChanged)
		}
	}
	st = env.Status(t, name)
	for i := 0; i < 4; i++ {
		if faults, ok := jget(st, "ports", i, "faults").([]any); !ok || len(faults) != 0 {
			t.Errorf("after clear-all: port %d faults = %v, want []", i+1, jget(st, "ports", i, "faults"))
		}
	}
	out, code, stderr = env.Sil(t, "fault", "clear", "-i", name)
	if code != 0 {
		t.Fatalf("second sil fault clear: exit %d: %v\nstderr: %s", code, out, stderr)
	}
	all, _ = out["ports"].([]any)
	if len(all) != 4 {
		t.Fatalf("second sil fault clear printed %d entries, want 4: %v", len(all), out)
	}
	for i := range all {
		if !reflect.DeepEqual(jget(out, "ports", i, "changed"), []any{}) {
			t.Errorf("second clear-all entry %d changed = %v, want []", i, jget(out, "ports", i, "changed"))
		}
	}
	t.Logf("observed: clear 1 left port 2 stuck; clear-all answered four entries (port 2 cleared) and a second clear-all changed nothing")

	// Bad arguments: a kind without a port is not expressible on the CLI (the port comes first); a bad
	// port and an unknown kind are refused by the server.
	out, code, _ = env.Sil(t, "fault", "clear", "9", "-i", name)
	if code != 1 || jget(out, "error", "code") != "invalid_argument" {
		t.Errorf("sil fault clear 9: exit %d, %v, want exit 1 with invalid_argument", code, out)
	}
	out, code, _ = env.Sil(t, "fault", "clear", "1", "nope", "-i", name)
	if code != 1 || jget(out, "error", "code") != "unknown_fault" {
		t.Errorf("sil fault clear 1 nope: exit %d, %v, want exit 1 with unknown_fault", code, out)
	}
}

// pollUntil calls pred every 200 ms of real time until it holds or d has passed.
func pollUntil(t *testing.T, d time.Duration, pred func() bool) bool {
	t.Helper()
	ctx, cancel := clock.WithTimeout(context.Background(), sysClock, d)
	defer cancel()
	for {
		if pred() {
			return true
		}
		if err := sysClock.Sleep(ctx, 200*time.Millisecond); err != nil {
			return false
		}
	}
}
