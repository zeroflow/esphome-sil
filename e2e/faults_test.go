//go:build sil_e2e

package e2e

import (
	"context"
	"fmt"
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

// fkInst is the instance of TestFaultKinds and TestFaultLifecycle: the load-test fan on every port.
type fkInst struct {
	env  *Env
	name string
	api  int
	key  string
}

// fkUp brings up one instance with the load-test fixture fan (pulse tach ppr 2, noise 0, start duty
// 0.10, no start delay, tau_up 0.5 s, tau_down 0.8 s, 100 m3/h and 2.0 W at 1700 rpm).
func fkUp(t *testing.T, name string) *fkInst {
	t.Helper()
	env := newEnv(t)
	env.Extra = append(env.Extra, "SIL_FAN_DIR="+filepath.Join(repoRoot(t), "testdata", "fans-v2"))
	api, key := modelAPI(t, env.Up(t, name, "--fan", "load-test"))
	return &fkInst{env: env, name: name, api: api, key: key}
}

// fault runs `sil fault args... -i name`.
func (in *fkInst) fault(t *testing.T, args ...string) (map[string]any, int, string) {
	t.Helper()
	return in.env.Sil(t, append(append([]string{"fault"}, args...), "-i", in.name)...)
}

// mustFault is fault requiring exit 0.
func (in *fkInst) mustFault(t *testing.T, args ...string) map[string]any {
	t.Helper()
	out, code, stderr := in.fault(t, args...)
	if code != 0 {
		t.Fatalf("sil fault %v: exit %d: %v\nstderr: %s", args, code, out, stderr)
	}
	return out
}

// setFan drives Fan n through the firmware's native API.
func (in *fkInst) setFan(t *testing.T, fan, speed int) {
	modelSetFan(t, in.env, in.api, in.key, fan, speed)
}

// fw is the firmware's current Fan n Speed.
func (in *fkInst) fw(t *testing.T, fan int) (float64, bool) {
	return firmwareFanSpeed(t, in.env, in.api, in.key, fmt.Sprintf("Fan %d Speed", fan))
}

// waitFW polls the firmware's Fan n Speed until pred holds (budget d) and returns the value.
func (in *fkInst) waitFW(t *testing.T, fan int, d time.Duration, what string, pred func(v float64) bool) float64 {
	t.Helper()
	var last float64
	if !pollUntil(t, d, func() bool {
		v, ok := in.fw(t, fan)
		last = v
		return ok && pred(v)
	}) {
		t.Fatalf("the firmware's Fan %d Speed is %v after %s, want %s", fan, last, d, what)
	}
	return last
}

// rpmWithin is a status predicate: port i's shaft rpm within tol of want.
func rpmWithin(i int, want, tol float64) func(map[string]any) bool {
	return func(st map[string]any) bool { return math.Abs(tracerPortValue(st, i, "rpm")-want) <= tol }
}

// nullable is ports[i].field of a status when it is a number (null gives ok false).
func nullable(st map[string]any, i int, field string) (float64, bool) {
	f, ok := jget(st, "ports", i, field).(float64)
	return f, ok
}

// faultKinds is the kind list of ports[i].faults of a status.
func faultKinds(st map[string]any, i int) []string {
	kinds := []string{}
	for _, f := range jgetSlice(st, "ports", i, "faults") {
		kinds = append(kinds, fmt.Sprint(jget(f, "kind")))
	}
	return kinds
}

// TestFaultKinds is roadmap criteria 1 to 3 against the real firmware: every kind of the catalog
// as the firmware's Fan N Speed entity and the status read it, and every refusal with its code. One
// instance, one port per group of subtests; each subtest clears what it set.
func TestFaultKinds(t *testing.T) {
	in := fkUp(t, "e2e-faultkinds")

	t.Run("tach", func(t *testing.T) {
		in.setFan(t, 1, 60)
		in.env.WaitStatus(t, in.name, 20*time.Second, rpmWithin(0, 1300, 2))
		in.waitFW(t, 1, 20*time.Second, "above 1200 before the faults", func(v float64) bool { return v > 1200 })

		// tach_dead: the shaft and its derived values are untouched, the tach path reads 0.
		in.mustFault(t, "set", "1", "tach_dead")
		st := in.env.WaitStatus(t, in.name, 5*time.Second, func(st map[string]any) bool {
			v, ok := nullable(st, 0, "tach_rpm")
			return ok && v == 0
		})
		air, _ := nullable(st, 0, "airflow_m3h")
		pow, _ := nullable(st, 0, "power_w")
		if rpm := tracerPortValue(st, 0, "rpm"); math.Abs(rpm-1300) > 2 || air <= 0 || pow <= 0 {
			t.Errorf("tach_dead: status rpm %v airflow %v power %v, want rpm 1300 and both derived values above 0", rpm, air, pow)
		}
		v := in.waitFW(t, 1, 20*time.Second, "0", func(v float64) bool { return v == 0 })
		t.Logf("tach_dead: status rpm %.1f airflow %.2f m3/h power %.3f W, tach_rpm 0, firmware Fan 1 Speed %v", tracerPortValue(st, 0, "rpm"), air, pow, v)
		in.mustFault(t, "clear", "1", "tach_dead")
		in.waitFW(t, 1, 20*time.Second, "above 1200 after the clear", func(v float64) bool { return v > 1200 })

		// wrong_ppr ppr=4: twice the pulses per revolution, twice the reading.
		in.mustFault(t, "set", "1", "wrong_ppr", "ppr=4")
		st = in.env.WaitStatus(t, in.name, 5*time.Second, func(st map[string]any) bool {
			v, ok := nullable(st, 0, "tach_rpm")
			return ok && math.Abs(v-2600) <= 30
		})
		v = in.waitFW(t, 1, 20*time.Second, "within 60 of 2600", func(v float64) bool { return math.Abs(v-2600) <= 60 })
		tach, _ := nullable(st, 0, "tach_rpm")
		if rpm := tracerPortValue(st, 0, "rpm"); math.Abs(rpm-1300) > 2 {
			t.Errorf("wrong_ppr: status rpm %v, want 1300 (the shaft is untouched)", rpm)
		}
		t.Logf("wrong_ppr ppr=4: status rpm %.1f tach_rpm %.1f, firmware Fan 1 Speed %v", tracerPortValue(st, 0, "rpm"), tach, v)
		in.mustFault(t, "clear", "1", "wrong_ppr")
		in.waitFW(t, 1, 20*time.Second, "back within 60 of 1300", func(v float64) bool { return math.Abs(v-1300) <= 60 })

		// intermittent loss=0.5: about half of the pulses are lost, so about half the reading; the
		// loss only ever lowers a gate's count, so no reading exceeds the healthy one.
		in.mustFault(t, "set", "1", "intermittent", "loss=0.5")
		in.waitFW(t, 1, 20*time.Second, "below 1000", func(v float64) bool { return v < 1000 })
		series := ioSamples(t, ioWatch(t, in.api, in.key, 8), "Fan 1 Speed")
		if len(series) < 4 {
			t.Fatalf("intermittent: only %d Fan 1 Speed readings in 8 s: %v", len(series), series)
		}
		var sum, peak float64
		for _, s := range series {
			sum += s[1]
			peak = math.Max(peak, s[1])
		}
		mean := sum / float64(len(series))
		if math.Abs(mean-650) > 0.15*650 || peak >= 1300+60 {
			t.Errorf("intermittent loss=0.5: Fan 1 Speed mean %.0f over %d readings (peak %.0f), want within 15%% of 650 and below 1360", mean, len(series), peak)
		}
		if rpm := tracerPortValue(in.env.Status(t, in.name), 0, "rpm"); math.Abs(rpm-1300) > 2 {
			t.Errorf("intermittent: status rpm %v, want 1300", rpm)
		}
		t.Logf("intermittent loss=0.5: firmware Fan 1 Speed mean %.0f over %d readings, peak %.0f (healthy 1300)", mean, len(series), peak)
		in.mustFault(t, "clear", "1")
	})

	t.Run("degraded_frozen", func(t *testing.T) {
		in.setFan(t, 2, 100)
		in.env.WaitStatus(t, in.name, 20*time.Second, rpmWithin(1, 1700, 2))

		in.mustFault(t, "set", "2", "degraded", "max_rpm=0.5", "tau=2")
		st := in.env.WaitStatus(t, in.name, 30*time.Second, rpmWithin(1, 850, 2))
		air, _ := nullable(st, 1, "airflow_m3h")
		pow, _ := nullable(st, 1, "power_w")
		if math.Abs(air-50) > 1 || math.Abs(pow-0.25) > 0.01 {
			t.Errorf("degraded: airflow %v power %v, want 50 +-1 and 0.25 +-0.01", air, pow)
		}
		v := in.waitFW(t, 2, 20*time.Second, "within 60 of 850", func(v float64) bool { return math.Abs(v-850) <= 60 })
		t.Logf("degraded max_rpm=0.5 tau=2 at speed 100: status rpm %.1f airflow %.2f power %.3f, firmware Fan 2 Speed %v", tracerPortValue(st, 1, "rpm"), air, pow, v)

		// frozen replaces degraded (one fault per group) and holds the shaft where it is.
		out := in.mustFault(t, "set", "2", "frozen")
		wantChanged := []any{
			map[string]any{"kind": "degraded", "action": "replaced"},
			map[string]any{"kind": "frozen", "action": "set"},
		}
		if got := jget(out, "ports", 0, "changed"); !reflect.DeepEqual(got, wantChanged) {
			t.Fatalf("frozen over degraded: changed %v, want %v", got, wantChanged)
		}
		held := tracerPortValue(in.env.Status(t, in.name), 1, "rpm")
		in.setFan(t, 2, 20)
		var lo, hi = held, held
		n := modelObserve(t, in.env, in.name, 5*time.Second, func(st map[string]any) {
			r := tracerPortValue(st, 1, "rpm")
			lo, hi = math.Min(lo, r), math.Max(hi, r)
			if math.Abs(r-held) > 1 {
				t.Errorf("frozen: rpm %v, want within 1 of %v while the duty changes", r, held)
			}
		})
		duty := tracerPortValue(in.env.Status(t, in.name), 1, "duty")
		if n < 3 || duty != 0.2 {
			t.Errorf("frozen: %d samples, duty %v at the end, want at least 3 and the duty at 0.2", n, duty)
		}
		t.Logf("frozen: rpm held at %.2f (min %.2f max %.2f) over %d samples while the duty went 1.0 -> %v", held, lo, hi, n, duty)
		in.mustFault(t, "clear", "2", "frozen")
		st = in.env.WaitStatus(t, in.name, 10*time.Second, func(st map[string]any) bool { return tracerPortValue(st, 1, "rpm") < held-200 })
		t.Logf("frozen cleared: rpm falls towards 520, now %.1f", tracerPortValue(st, 1, "rpm"))
	})

	t.Run("start", func(t *testing.T) {
		if s := modelPortState(in.env.Status(t, in.name), 2); s != "stopped" {
			t.Fatalf("port 3 state %q before the start faults, want stopped", s)
		}
		in.mustFault(t, "set", "3", "no_start")
		in.setFan(t, 3, 60)
		n := modelObserve(t, in.env, in.name, 5*time.Second, func(st map[string]any) {
			if r, s := tracerPortValue(st, 2, "rpm"), modelPortState(st, 2); r != 0 || s != "stopped" {
				t.Errorf("no_start at speed 60: rpm %v state %q, want 0 and stopped", r, s)
			}
		})
		t.Logf("no_start: port 3 stayed stopped at 0 rpm over %d samples at duty 0.60", n)
		in.setFan(t, 3, 0)
		in.env.WaitStatus(t, in.name, 10*time.Second, func(st map[string]any) bool { return tracerPortValue(st, 2, "duty") == 0 })

		// late_start replaces no_start: the effective start duty is 0.10 + 0.5 = 0.6 and the delay 2 s.
		out := in.mustFault(t, "set", "3", "late_start", "start_duty=0.5", "delay_s=2")
		if got := jget(out, "ports", 0, "changed", 0); !reflect.DeepEqual(got, map[string]any{"kind": "no_start", "action": "replaced"}) {
			t.Errorf("late_start over no_start: first change %v, want no_start replaced", got)
		}
		in.setFan(t, 3, 50)
		n = modelObserve(t, in.env, in.name, 5*time.Second, func(st map[string]any) {
			if r, s := tracerPortValue(st, 2, "rpm"), modelPortState(st, 2); r != 0 || s != "stopped" {
				t.Errorf("late_start at speed 50: rpm %v state %q, want 0 and stopped (below 0.6)", r, s)
			}
		})
		t.Logf("late_start start_duty=0.5: port 3 stayed stopped at duty 0.50 over %d samples", n)
		in.setFan(t, 3, 60)
		at := in.env.WaitStatus(t, in.name, 10*time.Second, func(st map[string]any) bool { return tracerPortValue(st, 2, "duty") == 0.6 })
		t0 := modelSimTime(at)
		st := in.env.WaitStatus(t, in.name, 10*time.Second, func(st map[string]any) bool { return modelSimTime(st) >= t0+1 })
		if r, s := tracerPortValue(st, 2, "rpm"), modelPortState(st, 2); r != 0 || s != "stopped" {
			t.Errorf("late_start: rpm %v state %q at sim %.2f s (duty set at %.2f s), want still 0 and stopped within the 2 s delay", r, s, modelSimTime(st), t0)
		}
		st = in.env.WaitStatus(t, in.name, 6*time.Second, func(st map[string]any) bool { return modelPortState(st, 2) == "running" })
		t.Logf("late_start delay_s=2: stopped at sim %.2f s, running at sim %.2f s (duty set at %.2f s), rpm %.1f", t0+1, modelSimTime(st), t0, tracerPortValue(st, 2, "rpm"))
		in.mustFault(t, "clear", "3")
	})

	t.Run("unplugged", func(t *testing.T) {
		in.setFan(t, 4, 60)
		in.mustFault(t, "set", "4", "degraded", "max_rpm=0.5")
		in.env.WaitStatus(t, in.name, 30*time.Second, rpmWithin(3, 650, 2))
		in.mustFault(t, "set", "4", "unplugged")
		st := in.env.Status(t, in.name)
		if got := faultKinds(st, 3); !reflect.DeepEqual(got, []string{"degraded", "unplugged"}) {
			t.Errorf("port 4 faults %v, want [degraded unplugged] in activation order", got)
		}
		for _, f := range []string{"rpm", "airflow_m3h", "power_w"} {
			if v, ok := nullable(st, 3, f); !ok || v != 0 {
				t.Errorf("unplugged: port 4 %s = %v (a number: %v), want 0", f, jget(st, "ports", 3, f), ok)
			}
		}
		v := in.waitFW(t, 4, 20*time.Second, "0", func(v float64) bool { return v == 0 })
		t.Logf("unplugged over degraded: faults %v, status rpm/airflow/power 0, firmware Fan 4 Speed %v", faultKinds(st, 3), v)

		in.mustFault(t, "clear", "4", "unplugged")
		st = in.env.WaitStatus(t, in.name, 20*time.Second, rpmWithin(3, 650, 2))
		if got := faultKinds(st, 3); !reflect.DeepEqual(got, []string{"degraded"}) {
			t.Errorf("port 4 faults %v after the replug, want [degraded]", got)
		}
		t.Logf("replug: rpm %.1f, degraded still applies", tracerPortValue(st, 3, "rpm"))
		in.mustFault(t, "clear", "4")
	})

	t.Run("refused", func(t *testing.T) {
		before := in.env.Status(t, in.name)
		cases := []struct {
			args []string
			code string
		}{
			{[]string{"set", "1", "nope"}, "unknown_fault"},
			{[]string{"set", "9", "stuck"}, "invalid_argument"},
			{[]string{"set", "1", "degraded", "tau=11"}, "value_out_of_range"},
			{[]string{"set", "1", "degraded", "speed=1"}, "unknown_key"},
		}
		for _, c := range cases {
			out, code, _ := in.fault(t, c.args...)
			if code != 1 || jget(out, "error", "code") != c.code {
				t.Errorf("sil fault %v: exit %d, %v, want exit 1 with %s", c.args, code, out, c.code)
			}
		}
		after := in.env.Status(t, in.name)
		for i := 0; i < 4; i++ {
			if !reflect.DeepEqual(jget(before, "ports", i, "faults"), jget(after, "ports", i, "faults")) {
				t.Errorf("port %d faults changed by refused input: %v -> %v", i+1, jget(before, "ports", i, "faults"), jget(after, "ports", i, "faults"))
			}
		}
		for i := 0; i < 2; i++ {
			if out, code, _ := in.fault(t, "clear"); code != 0 {
				t.Errorf("sil fault clear (run %d): exit %d, %v, want 0", i+1, code, out)
			}
		}
		t.Logf("refused: unknown_fault, invalid_argument, value_out_of_range and unknown_key all exit 1 and leave the faults as they were; clear exits 0 twice")
	})
}

// portFaultKinds is the active fault kinds of the four ports of a status, in port order.
func portFaultKinds(st map[string]any) [4][]string {
	var out [4][]string
	for i := range out {
		out[i] = faultKinds(st, i)
	}
	return out
}

// faultLine is the index in lines of the first fault event with this port, id, action and reason
// (reason "" means any), or -1.
func faultLine(lines []map[string]any, port int, id, action, reason string) int {
	for i, m := range lines {
		if m["k"] == "fault" && m["port"] == float64(port) && m["id"] == id && m["action"] == action {
			if r, _ := m["reason"].(string); reason == "" || r == reason {
				return i
			}
		}
	}
	return -1
}

// TestFaultLifecycle is roadmap criterion 4 through real restarts: faults are kept across `sil fw
// restart` and the firmware sees them at once, a fan swap clears that port's faults (reason
// fan_swap, before the fan event), `sil sim restart` and `sil down` clear every fault (reason
// engine_stopped, before the restart or the stopped line), and the next `sil up` starts healthy.
func TestFaultLifecycle(t *testing.T) {
	const name = "e2e-faultlife"
	in := fkUp(t, name)
	in.setFan(t, 1, 60)
	in.setFan(t, 2, 60)
	in.env.WaitStatus(t, name, 20*time.Second, func(st map[string]any) bool {
		return tracerPortValue(st, 0, "rpm") > 1000 && tracerPortValue(st, 1, "rpm") > 1000
	})
	in.mustFault(t, "set", "1", "stuck")
	in.mustFault(t, "set", "2", "degraded", "max_rpm=0.5")
	healthy := [4][]string{{"stuck"}, {"degraded"}, {}, {}}
	if got := portFaultKinds(in.env.Status(t, name)); !reflect.DeepEqual(got, healthy) {
		t.Fatalf("faults after the sets = %v, want %v", got, healthy)
	}
	w := watchStart(t, in.env, "watch", "--kind", "fault,fan,sim", "-i", name)
	w.until(t, 10*time.Second, "the watch snapshot", func(m map[string]any) bool { return m["k"] == "snapshot" })

	t.Run("fw_restart_keeps", func(t *testing.T) {
		if out, code, stderr := in.env.Sil(t, "fw", "restart", name); code != 0 {
			t.Fatalf("sil fw restart: exit %d: %v\nstderr: %s", code, out, stderr)
		}
		if got := portFaultKinds(in.env.Status(t, name)); !reflect.DeepEqual(got, healthy) {
			t.Fatalf("faults right after the firmware restart = %v, want %v (kept)", got, healthy)
		}
		in.env.WaitStatus(t, name, 30*time.Second, func(st map[string]any) bool {
			return st["phase"] == "ready" && jget(st, "firmware", "bus_connected") == true
		})
		// The restarted firmware boots with its fans off; drive them again.
		in.setFan(t, 1, 60)
		in.setFan(t, 2, 60)
		st := in.env.WaitStatus(t, name, 20*time.Second, func(st map[string]any) bool {
			return tracerPortValue(st, 0, "duty") == 0.6 && tracerPortValue(st, 1, "duty") == 0.6
		})
		if rpm := tracerPortValue(st, 0, "rpm"); rpm != 0 {
			t.Errorf("port 1 rpm %v at duty 0.6 after the firmware restart, want 0 (stuck kept)", rpm)
		}
		in.env.WaitStatus(t, name, 30*time.Second, rpmWithin(1, 650, 2))
		v1 := in.waitFW(t, 1, 20*time.Second, "0", func(v float64) bool { return v == 0 })
		v2 := in.waitFW(t, 2, 20*time.Second, "within 60 of 650", func(v float64) bool { return math.Abs(v-650) <= 60 })
		t.Logf("after fw restart: faults kept %v, firmware Fan 1 Speed %v (stuck), Fan 2 Speed %v (degraded max_rpm 0.5 of 1300)", portFaultKinds(in.env.Status(t, name)), v1, v2)
		// No fault event on the stream for a firmware restart.
		quiet := sysClock.Now() + time.Second
		for left := quiet - sysClock.Now(); left > 0; left = quiet - sysClock.Now() {
			if m, ok := w.nextOrTimeout(t, left); ok && m["k"] == "fault" {
				t.Fatalf("the firmware restart produced the fault line %v", m)
			}
		}
	})

	t.Run("fan_swap_clears_that_port", func(t *testing.T) {
		out, code, stderr := in.env.Sil(t, "set", "port2.fan=load-test", "-i", name)
		if code != 0 {
			t.Fatalf("sil set port2.fan=load-test: exit %d: %v\nstderr: %s", code, out, stderr)
		}
		_, read := w.until(t, 10*time.Second, "the fan event of port 2", func(m map[string]any) bool {
			return m["k"] == "fan" && m["port"] == float64(2)
		})
		clr, fan := faultLine(read, 2, "degraded", "clear", "fan_swap"), len(read)-1
		if clr < 0 || clr > fan {
			t.Fatalf("lines %v: want the degraded clear with reason fan_swap before the fan event", read)
		}
		got := portFaultKinds(in.env.Status(t, name))
		if want := [4][]string{{"stuck"}, {}, {}, {}}; !reflect.DeepEqual(got, want) {
			t.Errorf("faults after the swap = %v, want %v", got, want)
		}
		t.Logf("fan swap on port 2: degraded cleared with reason fan_swap (line %d) before the fan event (line %d); port 1 still stuck", clr, fan)
	})

	t.Run("sim_restart_clears", func(t *testing.T) {
		if out, code, stderr := in.env.Sil(t, "sim", "restart", name); code != 0 {
			t.Fatalf("sil sim restart: exit %d: %v\nstderr: %s", code, out, stderr)
		}
		_, read := w.until(t, 20*time.Second, "sim restarted", func(m map[string]any) bool { return m["k"] == "sim" && m["v"] == "restarted" })
		clr, rst := faultLine(read, 1, "stuck", "clear", "engine_stopped"), len(read)-1
		if clr < 0 || clr > rst {
			t.Fatalf("lines %v: want the stuck clear with reason engine_stopped before sim restarted", read)
		}
		st := in.env.WaitStatus(t, name, 30*time.Second, func(st map[string]any) bool { return st["phase"] == "ready" })
		if got := portFaultKinds(st); !reflect.DeepEqual(got, [4][]string{{}, {}, {}, {}}) {
			t.Errorf("faults after the sim restart = %v, want none", got)
		}
		out, code, stderr := in.env.Sil(t, "history", "-i", name)
		if code != 0 {
			t.Fatalf("sil history: exit %d: %v\nstderr: %s", code, out, stderr)
		}
		hist, _ := out["faults"].([]any)
		var lines []map[string]any
		for _, h := range hist {
			m, _ := h.(map[string]any)
			lines = append(lines, m)
		}
		if faultLine(lines, 1, "stuck", "set", "") < 0 || faultLine(lines, 1, "stuck", "clear", "engine_stopped") < 0 {
			t.Errorf("history faults %v, want a set and an engine_stopped clear of stuck on port 1", lines)
		}
		if at, ok := out["faults_at_start"].([]any); !ok || len(at) != 0 {
			t.Errorf("history faults_at_start = %v, want []", out["faults_at_start"])
		}
		t.Logf("sim restart: stuck cleared with reason engine_stopped (line %d) before sim restarted (line %d); history has %d fault events, faults_at_start []", clr, rst, len(lines))
	})

	t.Run("down_clears_and_up_is_healthy", func(t *testing.T) {
		in.mustFault(t, "set", "1", "stuck")
		w.until(t, 10*time.Second, "the stuck set event", func(m map[string]any) bool {
			return m["k"] == "fault" && m["id"] == "stuck" && m["action"] == "set"
		})
		if out, code, stderr := in.env.Sil(t, "down", name); code != 0 {
			t.Fatalf("sil down: exit %d: %v\nstderr: %s", code, out, stderr)
		}
		_, read := w.until(t, 10*time.Second, "the stopped line", func(m map[string]any) bool { return m["k"] == "stopped" })
		if faultLine(read, 1, "stuck", "clear", "engine_stopped") < 0 {
			t.Errorf("lines %v: want the stuck clear with reason engine_stopped before stopped", read)
		}
		in.env.Up(t, name, "--fan", "load-test")
		got := portFaultKinds(in.env.Status(t, name))
		if !reflect.DeepEqual(got, [4][]string{{}, {}, {}, {}}) {
			t.Errorf("faults after down and up = %v, want none (nothing persisted)", got)
		}
		t.Logf("down: stuck cleared with reason engine_stopped before stopped; the next up starts healthy")
	})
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
