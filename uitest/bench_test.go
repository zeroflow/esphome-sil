//go:build sil_ui

package uitest

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apperr"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/events"
	"github.com/zeroflow/esphome-sil/internal/fanlib"
	"github.com/zeroflow/esphome-sil/internal/model"
)

// call is one recorded call on the bench: the operation, its arguments as text and when it came
// (sysClock time).
type call struct {
	Op   string
	Args string
	At   time.Duration
}

// bench is a fake instance behind the real web handler. It embeds control.Control, so a method
// the tests do not need yet panics if the page calls it; later plans add the methods they use.
// Status, Watch and the helpers below are all the page needs to show readouts.
type bench struct {
	control.Control

	mu     sync.Mutex
	st     control.Status
	broker *events.Broker
	calls  []call
	fail   map[string]error
	drop   chan struct{} // closed by DropStreams; replaced by a fresh one
	hold   chan struct{} // non-nil while the snapshot is held

	inject map[chan events.Event]struct{} // the running Watch calls, for Inject

	btnHold chan struct{} // non-nil while SetButton calls wait before they apply

	stall map[string]bool // button ops whose next call never answers (StallNext)

	watchErr error // returned by the next Watch after its snapshot (FailWatchAfterSnapshot)

	histHold chan struct{}                                      // non-nil while History answers are held
	histFn   func(control.HistoryRequest) control.HistoryResult // replaces the broker's history when set

	catalog    []control.FaultKindInfo // replaces the shipped fault catalog when set (SetCatalog)
	muteFaults bool                    // fault changes mutate the status without events (MuteFaultEvents)
	faultHold  chan struct{}           // non-nil while SetFault and ClearFault wait before they apply
}

// benchKey is a fixed 44-character base64 string standing in for the API key.
const benchKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{
		broker: events.NewBroker(),
		fail:   map[string]error{},
		drop:   make(chan struct{}),
	}
	t.Cleanup(b.broker.Close)
	b.st = control.Status{
		Schema:   control.SchemaVersion,
		Instance: "ui-bench",
		Phase:    control.PhaseReady,
		API: control.APIStatus{
			DeviceName: "ui-bench", MAC: "98:35:69:ab:f6:79", Host: "127.0.0.1", Port: 6054, Key: benchKey, Ready: true,
		},
		Firmware: control.FirmwareStatus{PID: 4242, Running: true, BusConnected: true},
		Sim:      control.SimStatus{TimeS: 12.3, TimeFactor: 1, BusProto: 1},
		Web:      control.WebStatus{Listen: "0.0.0.0", Port: 8054, URL: "http://127.0.0.1:8054/"},
		Env:      control.EnvStatus{Temperature: 22, Humidity: 45},
		Buttons:  map[string]bool{"usr1": false, "usr2": false, "usr3": false},
		LEDs: control.LEDStatus{
			Strip: []string{"#000000", "#000000", "#000000", "#000000", "#000000"},
			Segments: map[string][]int{
				"board": {0}, "fan1": {1}, "fan2": {2}, "fan3": {3}, "fan4": {4},
			},
		},
		Warnings: []string{},
	}
	for i := 1; i <= 4; i++ {
		b.st.Ports = append(b.st.Ports, control.PortStatus{
			Port: i, Fan: "arctic-p12-pwm-pst", Duty: 0.4, RPM: float64(1000 + 100*i), State: "running",
			Faults: []control.Fault{},
		})
	}
	// Port 1 reports a tach reading, airflow and power; the other ports report null for all three.
	b.st.Ports[0].TachRPM, b.st.Ports[0].AirflowM3h, b.st.Ports[0].PowerW = f64(1080), f64(61.2), f64(0.32)
	return b
}

func (b *bench) record(op string, args ...any) {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = fmt.Sprint(a)
	}
	b.calls = append(b.calls, call{Op: op, Args: strings.Join(parts, " "), At: sysClock.Now()})
}

// enter records a call and returns the error armed for op by FailNext (once).
func (b *bench) enter(op string, args ...any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record(op, args...)
	if err := b.fail[strings.ToLower(op)]; err != nil {
		delete(b.fail, strings.ToLower(op))
		return err
	}
	return nil
}

// clone copies a Status so a caller never shares maps and slices with the bench.
func clone(st control.Status) control.Status {
	raw, err := json.Marshal(st)
	if err != nil {
		panic(err)
	}
	var out control.Status
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}

// Status implements control.Control.
func (b *bench) Status(ctx context.Context) (control.Status, error) {
	if err := b.enter("Status"); err != nil {
		return control.Status{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return clone(b.st), nil
}

// Watch mirrors supervisor.Watch: subscribe first, then take the status and the broker's seq under
// one lock, send the snapshot, forward the events above that seq, send the stopped line when the
// subscription closes. After DropStreams it returns an error without a stopped line.
func (b *bench) Watch(ctx context.Context, req control.WatchRequest, send func(v any) error) error {
	if err := b.enter("Watch", strings.Join(req.Kinds, ",")); err != nil {
		return err
	}
	b.mu.Lock()
	drop, hold := b.drop, b.hold
	b.mu.Unlock()
	sub, err := b.broker.Subscribe(req.Kinds)
	switch {
	case err == events.ErrClosed:
		return apperr.Failed("stopping", "the instance is shutting down", nil)
	case err != nil:
		return apperr.Failed("invalid_argument", err.Error(), nil)
	}
	defer sub.Close()
	injected := make(chan events.Event, 16)
	b.mu.Lock()
	if b.inject == nil {
		b.inject = map[chan events.Event]struct{}{}
	}
	b.inject[injected] = struct{}{}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.inject, injected)
		b.mu.Unlock()
	}()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	b.mu.Lock()
	st := clone(b.st)
	seq := b.broker.Seq()
	b.mu.Unlock()
	if err := send(control.SnapshotLine{T: int64(st.Sim.TimeS * 1e6), K: "snapshot", Seq: seq, Status: st}); err != nil {
		return err
	}
	b.mu.Lock()
	after := b.watchErr
	b.watchErr = nil
	b.mu.Unlock()
	if after != nil {
		return after
	}
	for {
		select {
		case ev, ok := <-sub.C():
			if !ok {
				return send(control.NewStoppedLine(sysClock.Now()))
			}
			if ev.K != "lagged" && ev.Seq <= seq {
				continue
			}
			if err := send(ev); err != nil {
				return err
			}
		case ev := <-injected:
			if err := send(ev); err != nil {
				return err
			}
		case <-drop:
			return apperr.Infra("control_unreachable", "the stream was dropped", nil)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Emit applies mutate to the status and publishes ev under one lock, so a snapshot taken by Watch
// contains exactly the events with a lower or equal seq. A zero ev.T becomes the sim time.
func (b *bench) Emit(ev events.Event, mutate func(*control.Status)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if mutate != nil {
		mutate(&b.st)
	}
	if ev.T == 0 {
		ev.T = int64(b.st.Sim.TimeS * 1e6)
	}
	b.broker.Publish(ev)
}

// Inject sends ev to every running Watch as it is, past the kind filter of its subscription: the
// lagged marker of a real instance is made by the subscription itself, so it reaches a stream
// whatever kinds it asked for, which Publish cannot imitate.
func (b *bench) Inject(ev events.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.inject {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Mutate changes the status without publishing an event: what a page sees only in its next snapshot.
func (b *bench) Mutate(mutate func(*control.Status)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	mutate(&b.st)
}

// DropStreams makes every running Watch return an error without a stopped line (a lost
// connection); streams opened later work normally.
func (b *bench) DropStreams() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("DropStreams")
	close(b.drop)
	b.drop = make(chan struct{})
}

// Stop ends the instance: every stream gets the stopped line and later Watch calls fail.
func (b *bench) Stop() {
	b.mu.Lock()
	b.record("Stop")
	b.mu.Unlock()
	b.broker.Close()
}

// HoldSnapshot makes Watch calls wait before they send the snapshot, until ReleaseSnapshot.
func (b *bench) HoldSnapshot() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hold == nil {
		b.hold = make(chan struct{})
	}
}

// ReleaseSnapshot lets the held Watch calls (and later ones) send their snapshot.
func (b *bench) ReleaseSnapshot() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hold != nil {
		close(b.hold)
		b.hold = nil
	}
}

// History implements control.Control: the sample events of the broker within the window and its exact
// fault history (HistoryWithFaults: the fault events of the window and the faults active at its start),
// as the instance serves them. The broker's answer is computed when the request arrives and sent when
// ReleaseHistory lets it go (at once when it is not held), so a held answer is stale by the samples
// that arrive meanwhile, like a slow response on a real instance. When SetHistory gave a function,
// the answer is that function's result, computed when the answer is sent.
func (b *bench) History(ctx context.Context, r control.HistoryRequest) (control.HistoryResult, error) {
	if err := b.enter("History", r.WindowS); err != nil {
		return control.HistoryResult{}, err
	}
	b.mu.Lock()
	hold, fn := b.histHold, b.histFn
	b.mu.Unlock()
	seq, samples, faults, atStart, from := b.broker.HistoryWithFaults(time.Duration(r.WindowS * float64(time.Second)))
	res := control.HistoryResult{Seq: seq, WindowS: r.WindowS, Samples: samples, Faults: faults, FaultsAtStart: atStart, FaultsFrom: from}
	if n := len(samples); n > 0 {
		res.T = samples[n-1].T
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return control.HistoryResult{}, ctx.Err()
		}
	}
	if fn != nil {
		return fn(r), nil
	}
	return res, nil
}

// HoldHistory makes History answers wait until ReleaseHistory.
func (b *bench) HoldHistory() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.histHold == nil {
		b.histHold = make(chan struct{})
	}
}

// ReleaseHistory lets the held History answers (and later ones) go.
func (b *bench) ReleaseHistory() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.histHold != nil {
		close(b.histHold)
		b.histHold = nil
	}
}

// SetHistory makes History answer with fn(request), computed when the answer is sent, instead of the
// broker's samples.
func (b *bench) SetHistory(fn func(control.HistoryRequest) control.HistoryResult) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.histFn = fn
}

// Calls returns the recorded calls in order.
func (b *bench) Calls() []call {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]call(nil), b.calls...)
}

// callsOf returns the recorded calls of one operation.
func (b *bench) callsOf(op string) []call {
	var out []call
	for _, c := range b.Calls() {
		if c.Op == op {
			out = append(out, c)
		}
	}
	return out
}

// FailNext makes the next call of op (any letter case: "set", "Set") return err.
func (b *bench) FailNext(op string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fail[strings.ToLower(op)] = err
}

// waitCalls waits until op has been called n times (at least) and returns those calls.
func (b *bench) waitCalls(t *testing.T, op string, n int, d time.Duration) []call {
	t.Helper()
	ctx := within(t, d)
	for {
		if got := b.callsOf(op); len(got) >= n {
			return got
		}
		if err := sysClock.Sleep(ctx, 20*time.Millisecond); err != nil {
			t.Fatalf("waiting for %d %s calls, got %d: %v", n, op, len(b.callsOf(op)), err)
		}
	}
}

// Fans implements control.Control: every fan of the shipped library, sorted by id.
func (b *bench) Fans(ctx context.Context) (control.FansResult, error) {
	if err := b.enter("Fans"); err != nil {
		return control.FansResult{}, err
	}
	ids, err := fanlib.IDs()
	if err != nil {
		return control.FansResult{}, apperr.Infra("internal", err.Error(), nil)
	}
	res := control.FansResult{Fans: make([]control.FanInfo, 0, len(ids))}
	for _, id := range ids {
		p, err := fanlib.Load(id)
		if err != nil {
			return control.FansResult{}, apperr.Infra("internal", err.Error(), nil)
		}
		res.Fans = append(res.Fans, control.NewFanInfo(id, p))
	}
	return res, nil
}

// Set implements control.Control the way the page needs it: the call is recorded with its values as
// compact JSON (keys sorted), FailNext("set") answers with the armed error, and otherwise every pair
// is validated first (a known fan id for portN.fan, a number or numeric string for temperature and
// humidity; no ranges, so the tests choose the refusals) and then applied as the events `fan` and
// `env`, which also change the status.
func (b *bench) Set(ctx context.Context, r control.SetRequest) (control.SetResult, error) {
	raw, _ := json.Marshal(r.Values)
	if err := b.enter("Set", string(raw)); err != nil {
		return control.SetResult{}, err
	}
	ids, err := fanlib.IDs()
	if err != nil {
		return control.SetResult{}, apperr.Infra("internal", err.Error(), nil)
	}
	keys := make([]string, 0, len(r.Values))
	for k := range r.Values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	type change struct {
		ev     events.Event
		mutate func(*control.Status)
	}
	var changes []change
	applied := map[string]any{}
	for _, k := range keys {
		text := strings.TrimSpace(string(r.Values[k]))
		var port int
		if _, err := fmt.Sscanf(k, "port%d.fan", &port); err == nil && port >= 1 && port <= len(b.st.Ports) {
			var id string
			if json.Unmarshal([]byte(text), &id) != nil || !contains(ids, id) {
				return control.SetResult{}, apperr.Failed("unknown_fan", fmt.Sprintf("unknown fan %s for %s", text, k),
					map[string]any{"key": k, "fan": text})
			}
			changes = append(changes, change{events.Event{K: "fan", Port: port, V: id}, func(st *control.Status) { st.Ports[port-1].Fan = id }})
			applied[k] = id
			continue
		}
		if k != "temperature" && k != "humidity" {
			return control.SetResult{}, apperr.Failed("unknown_key", fmt.Sprintf("unknown key %q", k), map[string]any{"key": k})
		}
		var v float64
		var s string
		if json.Unmarshal([]byte(text), &s) == nil {
			text = s
		}
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return control.SetResult{}, apperr.Failed("invalid_argument", fmt.Sprintf("%s needs a finite number, got %s", k, text),
				map[string]any{"key": k, "value": text})
		}
		key := k
		changes = append(changes, change{events.Event{K: "env", ID: key, V: v}, func(st *control.Status) {
			if key == "temperature" {
				st.Env.Temperature = v
			} else {
				st.Env.Humidity = v
			}
		}})
		applied[k] = v
	}
	for _, c := range changes {
		b.Emit(c.ev, c.mutate)
	}
	return control.SetResult{Applied: applied}, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// SetButton implements control.Control the way the page needs it: the call is recorded as
// button.down (args: id and the max hold in ms, 0 when none) or button.up (args: id), FailNext of
// those names answers with the armed error, and otherwise the engine's strict rules apply (down on a
// held button is button_busy, up on a released one button_not_held) before the button event is
// published and the status changed.
func (b *bench) SetButton(ctx context.Context, id string, down bool, r control.DownRequest) (control.PressResult, error) {
	op := "button.up"
	var maxHold int64
	args := []any{id}
	if down {
		op = "button.down"
		if r.MaxHoldMS != nil {
			maxHold = *r.MaxHoldMS
		}
		args = append(args, maxHold)
	}
	if err := b.enter(op, args...); err != nil {
		return control.PressResult{}, err
	}
	b.mu.Lock()
	hold := b.btnHold
	stalled := b.stall[op]
	delete(b.stall, op)
	b.mu.Unlock()
	if stalled {
		// A request that is never answered and never applied: it ends only when the client gives up.
		<-ctx.Done()
		return control.PressResult{}, ctx.Err()
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return control.PressResult{}, ctx.Err()
		}
	}
	b.mu.Lock()
	held, known := b.st.Buttons[id]
	b.mu.Unlock()
	switch {
	case !known:
		return control.PressResult{}, apperr.Failed("input_not_available", fmt.Sprintf("this bench has no button %s", id), map[string]any{"button": id})
	case down && held:
		return control.PressResult{}, apperr.Failed("button_busy", fmt.Sprintf("%s is already held", id), map[string]any{"button": id})
	case !down && !held:
		return control.PressResult{}, apperr.Failed("button_not_held", fmt.Sprintf("%s is not held", id), map[string]any{"button": id})
	}
	b.Emit(events.Event{K: "button", ID: id, V: down}, func(st *control.Status) { st.Buttons[id] = down })
	action := "up"
	if down {
		action = "down"
	}
	return control.PressResult{Button: id, Action: action, Level: down, MaxHoldMS: maxHold}, nil
}

// AutoRelease is the engine's max-hold release of button id: a button event v false with reason
// max_hold, and the status changed.
func (b *bench) AutoRelease(id string) {
	b.Emit(events.Event{K: "button", ID: id, V: false, Reason: "max_hold"}, func(st *control.Status) { st.Buttons[id] = false })
}

// StallNext makes the next call of the button op ("button.down" or "button.up") hang: it is recorded,
// then neither answered nor applied until the client aborts the request (once).
func (b *bench) StallNext(op string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stall == nil {
		b.stall = map[string]bool{}
	}
	b.stall[op] = true
}

// HoldButtonEvents makes SetButton calls wait (after they are recorded) until ReleaseButtonEvents, so
// a test can see what the page shows between its request and the server's report.
func (b *bench) HoldButtonEvents() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.btnHold == nil {
		b.btnHold = make(chan struct{})
	}
}

// ReleaseButtonEvents lets the waiting SetButton calls (and later ones) go.
func (b *bench) ReleaseButtonEvents() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.btnHold != nil {
		close(b.btnHold)
		b.btnHold = nil
	}
}

// FailWatchAfterSnapshot makes the next Watch send its snapshot and then return err, which the WS
// adapter turns into the final {"error": ...} frame (once).
func (b *bench) FailWatchAfterSnapshot(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.watchErr = err
}

// SetPorts trims or extends the bench status to n ports (a new port copies port 1's shape, with no
// fault and null loads). Call it before the page loads.
func (b *bench) SetPorts(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n < len(b.st.Ports) {
		b.st.Ports = b.st.Ports[:n]
	}
	for len(b.st.Ports) < n {
		i := len(b.st.Ports) + 1
		b.st.Ports = append(b.st.Ports, control.PortStatus{
			Port: i, Fan: "arctic-p12-pwm-pst", Duty: 0.4, RPM: float64(1000 + 100*i), State: "running",
			Faults: []control.Fault{},
		})
	}
}

// SetCatalog makes Faults answer with kinds instead of the shipped catalog (nil restores it).
func (b *bench) SetCatalog(kinds []control.FaultKindInfo) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.catalog = kinds
}

// MuteFaultEvents makes SetFault and ClearFault change the status without publishing events: what a page
// sees only in its next snapshot, and never from a reply.
func (b *bench) MuteFaultEvents(mute bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.muteFaults = mute
}

// HoldFaults makes SetFault and ClearFault wait (after they are recorded) until ReleaseFaults, so a test
// can see what the page shows between a press and the server's report.
func (b *bench) HoldFaults() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.faultHold == nil {
		b.faultHold = make(chan struct{})
	}
}

// ReleaseFaults lets the waiting SetFault and ClearFault calls (and later ones) go.
func (b *bench) ReleaseFaults() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.faultHold != nil {
		close(b.faultHold)
		b.faultHold = nil
	}
}

// Faults implements control.Control: the catalog (the shipped one unless SetCatalog gave another) and
// the active faults per port of the bench status.
func (b *bench) Faults(ctx context.Context) (control.FaultsResult, error) {
	if err := b.enter("Faults"); err != nil {
		return control.FaultsResult{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	kinds := b.catalog
	if kinds == nil {
		kinds = control.NewFaultCatalog()
	}
	res := control.FaultsResult{Kinds: append([]control.FaultKindInfo{}, kinds...), Ports: []control.PortFaultList{}}
	for _, p := range clone(b.st).Ports {
		res.Ports = append(res.Ports, control.PortFaultList{Port: p.Port, Faults: p.Faults})
	}
	return res, nil
}

// waitFaultHold blocks while the faults are held.
func (b *bench) waitFaultHold(ctx context.Context) error {
	b.mu.Lock()
	hold := b.faultHold
	b.mu.Unlock()
	if hold == nil {
		return nil
	}
	select {
	case <-hold:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// modelFaults converts the wire faults of a bench port to the model's set.
func modelFaults(fs []control.Fault) model.Faults {
	out := make(model.Faults, 0, len(fs))
	for _, f := range fs {
		params := map[string]float64{}
		for k, v := range f.Params {
			params[k] = v
		}
		out = append(out, model.Fault{Kind: f.Kind, Params: params})
	}
	return out
}

// applyFaultChanges publishes one fault event per change (a replacement goes out as a clear with the
// reason replaced) and mutates the port's faults to follow them one by one, then returns the reply
// entry. With MuteFaultEvents the status is set to the result at once and nothing is published.
func (b *bench) applyFaultChanges(port int, next model.Faults, changes []model.FaultChange) control.PortFaults {
	b.mu.Lock()
	mute := b.muteFaults
	b.mu.Unlock()
	reply := control.PortFaults{Port: port, Faults: control.NewFaults(next), Changed: []control.FaultChange{}}
	for _, c := range changes {
		reply.Changed = append(reply.Changed, control.FaultChange{Kind: c.Kind, Action: c.Action})
	}
	if mute {
		b.Mutate(func(st *control.Status) { st.Ports[port-1].Faults = control.NewFaults(next) })
		return reply
	}
	for _, c := range changes {
		kind, _ := model.FaultKindOf(c.Kind)
		ev := events.Event{K: "fault", Port: port, ID: c.Kind, Group: kind.Group, Action: c.Action, V: copyParams(c.Params)}
		if c.Action == model.ActionReplaced {
			ev.Action, ev.Reason = model.ActionClear, "replaced"
		}
		c := c
		b.Emit(ev, func(st *control.Status) {
			cur := modelFaults(st.Ports[port-1].Faults)
			switch c.Action {
			case model.ActionSet, model.ActionUpdate:
				if i := indexKind(cur, c.Kind); i >= 0 {
					cur[i].Params = copyParams(c.Params)
				} else {
					cur = append(cur, model.Fault{Kind: c.Kind, Params: copyParams(c.Params)})
				}
			default:
				if i := indexKind(cur, c.Kind); i >= 0 {
					cur = append(cur[:i], cur[i+1:]...)
				}
			}
			st.Ports[port-1].Faults = control.NewFaults(cur)
		})
	}
	return reply
}

func indexKind(fs model.Faults, kind string) int {
	for i, f := range fs {
		if f.Kind == kind {
			return i
		}
	}
	return -1
}

func copyParams(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// portFaults returns the current faults of a bench port (1-based) as the model's set.
func (b *bench) portFaults(port int) model.Faults {
	b.mu.Lock()
	defer b.mu.Unlock()
	return modelFaults(b.st.Ports[port-1].Faults)
}

// badPort is the refusal of a port the bench does not have.
func (b *bench) badPort(port int) error {
	b.mu.Lock()
	n := len(b.st.Ports)
	b.mu.Unlock()
	if port < 1 || port > n {
		return apperr.Failed("invalid_argument", fmt.Sprintf("port %d is not one of 1..%d", port, n), map[string]any{"port": port, "known": fmt.Sprintf("1..%d", n)})
	}
	return nil
}

// SetFault implements control.Control the way the page needs it: the call is recorded with the request
// as compact JSON, FailNext("SetFault") answers with the armed error, and otherwise the request is
// validated (a port of the bench, a kind of model.FaultKinds, numeric params; no ranges) and applied by
// the model's set rules, as one fault event per change.
func (b *bench) SetFault(ctx context.Context, r control.FaultSetRequest) (control.FaultResult, error) {
	raw, _ := json.Marshal(r)
	if err := b.enter("SetFault", string(raw)); err != nil {
		return control.FaultResult{}, err
	}
	if err := b.waitFaultHold(ctx); err != nil {
		return control.FaultResult{}, err
	}
	if err := b.badPort(r.Port); err != nil {
		return control.FaultResult{}, err
	}
	kind, ok := model.FaultKindOf(r.Kind)
	if !ok {
		return control.FaultResult{}, apperr.Failed("unknown_fault", fmt.Sprintf("unknown fault %q", r.Kind), map[string]any{"kind": r.Kind})
	}
	params := kind.Defaults()
	for name, v := range r.Params {
		text := strings.TrimSpace(string(v))
		var s string
		if json.Unmarshal([]byte(text), &s) == nil {
			text = s
		}
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return control.FaultResult{}, apperr.Failed("invalid_argument", fmt.Sprintf("%s needs a finite number, got %s", name, text), map[string]any{"key": name, "value": text})
		}
		params[name] = f
	}
	next, changes := b.portFaults(r.Port).Set(model.Fault{Kind: r.Kind, Params: params})
	return control.FaultResult{Ports: []control.PortFaults{b.applyFaultChanges(r.Port, next, changes)}}, nil
}

// ClearFault implements control.Control the way the page needs it: recorded as compact JSON, FailNext
// ("ClearFault") answers with the armed error, and otherwise one kind of a port, a whole port or (no
// port) every port is cleared by the model's rules, as one fault event per change.
func (b *bench) ClearFault(ctx context.Context, r control.FaultClearRequest) (control.FaultResult, error) {
	raw, _ := json.Marshal(r)
	if err := b.enter("ClearFault", string(raw)); err != nil {
		return control.FaultResult{}, err
	}
	if err := b.waitFaultHold(ctx); err != nil {
		return control.FaultResult{}, err
	}
	var ports []int
	if r.Port == nil {
		b.mu.Lock()
		for _, p := range b.st.Ports {
			ports = append(ports, p.Port)
		}
		b.mu.Unlock()
	} else {
		if err := b.badPort(*r.Port); err != nil {
			return control.FaultResult{}, err
		}
		ports = []int{*r.Port}
	}
	res := control.FaultResult{Ports: []control.PortFaults{}}
	for _, port := range ports {
		cur := b.portFaults(port)
		var next model.Faults
		var changes []model.FaultChange
		if r.Kind != "" {
			if _, ok := model.FaultKindOf(r.Kind); !ok {
				return control.FaultResult{}, apperr.Failed("unknown_fault", fmt.Sprintf("unknown fault %q", r.Kind), map[string]any{"kind": r.Kind})
			}
			next, changes = cur.Clear(r.Kind)
		} else {
			next, changes = cur.ClearAll()
		}
		res.Ports = append(res.Ports, b.applyFaultChanges(port, next, changes))
	}
	return res, nil
}
