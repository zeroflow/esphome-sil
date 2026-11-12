//go:build sil_ui

package uitest

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/cdptest"
	"github.com/zeroflow/esphome-sil/internal/control"
	"github.com/zeroflow/esphome-sil/internal/events"
)

// The scope fault marks (D-18, D-19): wash, lane strips and flags drawn from fault events and from the
// history's fault data, and nothing else. The tests read the marks and the boxes of the last draw through
// plot.js (marksFor, faultMarkBoxes), so geometry is asserted without sampling pixels where it can be.

// markInterval, markFlag and markSet mirror plot.js marksFor.
type markInterval struct {
	Group string   `json:"group"`
	Kind  string   `json:"kind"`
	Label string   `json:"label"`
	T0    float64  `json:"t0"`
	T1    *float64 `json:"t1"`
}

type markFlag struct {
	T      float64 `json:"t"`
	Kind   string  `json:"kind"`
	Group  string  `json:"group"`
	Action string  `json:"action"`
	Label  string  `json:"label"`
}

type markSet struct {
	Intervals []markInterval `json:"intervals"`
	Flags     []markFlag     `json:"flags"`
}

// laneBox, flagBox and markBoxes mirror plot.js faultMarkBoxes (CSS px on the canvas).
type laneBox struct {
	Group string  `json:"group"`
	Kind  string  `json:"kind"`
	X0    float64 `json:"x0"`
	X1    float64 `json:"x1"`
	Y     float64 `json:"y"`
	H     float64 `json:"h"`
}

type flagBox struct {
	X          float64 `json:"x"`
	Label      string  `json:"label"`
	LabelDrawn bool    `json:"labelDrawn"`
	Action     string  `json:"action"`
	Kind       string  `json:"kind"`
}

type markBoxes struct {
	Lanes []laneBox `json:"lanes"`
	Flags []flagBox `json:"flags"`
}

// faultEv is a raw fault event of the server: port, kind (id), group and action at sec seconds of sim time.
func faultEv(port int, kind, group, action string, sec float64) events.Event {
	return events.Event{T: us(sec), K: "fault", Port: port, ID: kind, Group: group, Action: action, V: map[string]float64{}}
}

// marksOfPort reads the marks of a port.
func marksOfPort(t *testing.T, p *cdptest.Page, port int) markSet {
	t.Helper()
	var m markSet
	evalPlot(t, p, fmt.Sprintf(`__plot.marksFor(%d)`, port), &m)
	return m
}

// boxesOfPort reads the boxes the last draw of a port's scope used.
func boxesOfPort(t *testing.T, p *cdptest.Page, port int) markBoxes {
	t.Helper()
	var m markBoxes
	evalPlot(t, p, fmt.Sprintf(`__plot.faultMarkBoxes(%d)`, port), &m)
	return m
}

// waitCatalog waits until the fault catalog of the page has arrived (the keys are built from it, and the
// scope handed it to plot.js in the same step).
func waitCatalog(t *testing.T, p *cdptest.Page) {
	t.Helper()
	waitPlot(t, p, "the fault catalog", `document.querySelector('button.fkey') !== null`, 10*time.Second)
}

// openMarks opens the page on b with the plot module loaded and the catalog in.
func openMarks(t *testing.T, b *bench) (*cdptest.Page, string) {
	t.Helper()
	base := newSite(t, b)
	p := openPage(t, base)
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	importPlot(t, p)
	waitCatalog(t, p)
	return p, base
}

// pause sleeps d on the test clock.
func pause(t *testing.T, d time.Duration) {
	t.Helper()
	if err := sysClock.Sleep(within(t, d+5*time.Second), d); err != nil {
		t.Fatal(err)
	}
}

// publishTimeline publishes (duty 0.5, rpm 900) samples every 100 ms from `from` to `to` seconds and,
// before the first sample at or after its t, each event of evs (sorted by t), in batches the subscriber
// queue takes without lagging.
func publishTimeline(t *testing.T, b *bench, from, to float64, evs []events.Event) {
	t.Helper()
	n := int((to-from)*10 + 0.5)
	next := 0
	for i := 0; i < n; i++ {
		sec := from + 0.1*float64(i)
		for next < len(evs) && evs[next].T <= us(sec) {
			b.publish(evs[next])
			next++
		}
		b.publish(sampleEvent(sec, i == 0 && from == 0, f64(0.5), f64(900)))
		if i%40 == 39 {
			pause(t, 20*time.Millisecond)
		}
	}
	for ; next < len(evs); next++ {
		b.publish(evs[next])
	}
}

// waitNewest waits until port 1's ring ends at sec and the scope has been drawn with it.
func waitNewest(t *testing.T, p *cdptest.Page, sec float64) {
	t.Helper()
	last := float64(us(sec)) / 1e6
	waitPlot(t, p, fmt.Sprintf("the sample at %v s drawn", sec), fmt.Sprintf(`(() => { const r = __plot.ringFor(1), u = __plot.scopeFor(1);
	  return r.xs.length > 0 && r.xs[r.xs.length - 1] === %v && u.scales.x.max === %v; })()`, last, last), 20*time.Second)
}

// tmaxX is the canvas x (CSS px) of the newest sample of a port's ring.
func tmaxX(t *testing.T, p *cdptest.Page, port int) float64 {
	t.Helper()
	var x float64
	evalPlot(t, p, fmt.Sprintf(`(() => { const u = __plot.scopeFor(%[1]d), r = __plot.ringFor(%[1]d);
	  return u.valToPos(r.xs[r.xs.length - 1], 'x', true) / devicePixelRatio; })()`, port), &x)
	return x
}

// TestFaultMarksLive: a fault set on the bench reaches port 1's scope as one open interval and one set
// flag (nothing else on the other ports); the lane box ends at the newest sample; a clear closes the
// interval at the clear's time and adds a clear flag; an update adds an update flag and no interval.
func TestFaultMarksLive(t *testing.T) {
	b := newBench(t)
	p, _ := openMarks(t, b)
	publishRun(b, 20, 30, true, false)
	waitNewest(t, p, 29.9)
	ctx := within(t, 30*time.Second)
	at := func(sec float64) { b.Mutate(func(st *control.Status) { st.Sim.TimeS = sec }) }

	at(25)
	if _, err := b.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "stuck"}); err != nil {
		t.Fatal(err)
	}
	waitPlot(t, p, "the set flag", `__plot.marksFor(1).flags.length === 1`, 10*time.Second)
	m := marksOfPort(t, p, 1)
	if len(m.Intervals) != 1 || m.Intervals[0] != (markInterval{Group: "mech", Kind: "stuck", Label: "STUCK", T0: 25, T1: nil}) {
		t.Errorf("intervals after the set = %+v, want one open mech stuck interval from 25 s", m.Intervals)
	}
	if len(m.Flags) != 1 || m.Flags[0] != (markFlag{T: 25, Kind: "stuck", Group: "mech", Action: "set", Label: "STUCK"}) {
		t.Errorf("flags after the set = %+v, want one set flag of stuck at 25 s", m.Flags)
	}
	for _, port := range []int{2, 3, 4} {
		if o := marksOfPort(t, p, port); len(o.Intervals) != 0 || len(o.Flags) != 0 {
			t.Errorf("port %d has marks %+v for a fault of port 1", port, o)
		}
	}
	waitPlot(t, p, "the lane drawn", `__plot.faultMarkBoxes(1).lanes.length === 1`, 10*time.Second)
	waitNewest(t, p, 29.9)
	bx := boxesOfPort(t, p, 1)
	if len(bx.Lanes) != 1 || bx.Lanes[0].Group != "mech" || bx.Lanes[0].H != 6 || math.Abs(bx.Lanes[0].X1-tmaxX(t, p, 1)) > 0.01 {
		t.Errorf("lane boxes = %+v, want one 6 px mech lane ending at the newest sample (x %v)", bx.Lanes, tmaxX(t, p, 1))
	}

	// A clear closes the interval at the clear's time.
	at(27)
	if _, err := b.ClearFault(ctx, control.FaultClearRequest{Port: intp(1), Kind: "stuck"}); err != nil {
		t.Fatal(err)
	}
	waitPlot(t, p, "the clear flag", `__plot.marksFor(1).flags.length === 2`, 10*time.Second)
	m = marksOfPort(t, p, 1)
	one := 27.0
	if len(m.Intervals) != 1 || m.Intervals[0].T0 != 25 || m.Intervals[0].T1 == nil || *m.Intervals[0].T1 != one {
		t.Errorf("intervals after the clear = %+v, want the interval 25..27 s", m.Intervals)
	}
	if m.Flags[1] != (markFlag{T: 27, Kind: "stuck", Group: "mech", Action: "clear", Label: "STUCK"}) {
		t.Errorf("clear flag = %+v", m.Flags[1])
	}

	// degraded set, then updated in place: the update is a flag, not a second interval.
	at(28)
	if _, err := b.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "degraded"}); err != nil {
		t.Fatal(err)
	}
	at(29)
	if _, err := b.SetFault(ctx, control.FaultSetRequest{Port: 1, Kind: "degraded", Params: map[string]json.RawMessage{"max_rpm": json.RawMessage("0.5")}}); err != nil {
		t.Fatal(err)
	}
	waitPlot(t, p, "the update flag", `__plot.marksFor(1).flags.length === 4`, 10*time.Second)
	m = marksOfPort(t, p, 1)
	if len(m.Intervals) != 2 || m.Intervals[1].Kind != "degraded" || m.Intervals[1].T1 != nil || m.Intervals[1].T0 != 28 {
		t.Errorf("intervals after the update = %+v, want the closed stuck interval and one open degraded interval from 28 s", m.Intervals)
	}
	if m.Flags[3] != (markFlag{T: 29, Kind: "degraded", Group: "mech", Action: "update", Label: "DEGR"}) {
		t.Errorf("update flag = %+v", m.Flags[3])
	}
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}

// TestFaultMarksReload: the marks a reload draws equal the marks drawn before it (D-19, amended: the
// history is exact for every window): set, update, clear and a second set on two ports, a fault set 70 s
// before the newest sample (drawn from the left edge), and then a flood of 1500 events inside the window.
func TestFaultMarksReload(t *testing.T) {
	b := newBench(t)
	p, base := openMarks(t, b)
	evs := []events.Event{
		faultEv(3, "degraded", "mech", "set", 60), // active at the window start of the history, still active
		faultEv(1, "degraded", "mech", "set", 101),
		faultEv(1, "degraded", "mech", "update", 103),
		faultEv(1, "degraded", "mech", "clear", 106),
		faultEv(2, "intermittent", "tach", "set", 110),
		faultEv(1, "stuck", "mech", "set", 112),
		faultEv(2, "intermittent", "tach", "update", 115),
	}
	publishTimeline(t, b, 30, 130, evs)
	waitNewest(t, p, 129.9)
	waitPlot(t, p, "the marks", `__plot.marksFor(1).flags.length === 4 && __plot.marksFor(2).flags.length === 2 && __plot.marksFor(3).intervals.length === 1`, 20*time.Second)
	waitPlot(t, p, "the lanes drawn", `__plot.faultMarkBoxes(3).lanes.length === 1`, 10*time.Second)

	reload := func() {
		t.Helper()
		if err := p.Navigate(within(t, 20*time.Second), base+"/"); err != nil {
			t.Fatalf("reload: %v", err)
		}
		waitText(t, p, "#link", "LIVE", 15*time.Second)
		importPlot(t, p)
		waitCatalog(t, p)
	}
	all := func() [4]markSet {
		var out [4]markSet
		for i := range out {
			out[i] = marksOfPort(t, p, i+1)
		}
		return out
	}
	before := all()
	if len(before[2].Intervals) != 1 || before[2].Intervals[0].T1 != nil {
		t.Fatalf("port 3 marks before the reload = %+v, want its one open interval", before[2])
	}
	reload()
	waitNewest(t, p, 129.9)
	waitPlot(t, p, "the marks after the reload", `__plot.marksFor(3).intervals.length === 1 && __plot.marksFor(1).flags.length === 4`, 20*time.Second)
	after := all()
	if !reflect.DeepEqual(before, after) {
		t.Errorf("marks after the reload differ from those before:\n before %+v\n after  %+v", before, after)
	}
	// The fault set 70 s before the newest sample draws from the left edge of the plot.
	waitPlot(t, p, "the lanes drawn after the reload", `__plot.faultMarkBoxes(3).lanes.length === 1`, 10*time.Second)
	var left float64
	evalPlot(t, p, `__plot.scopeFor(3).bbox.left / devicePixelRatio`, &left)
	bx := boxesOfPort(t, p, 3)
	if len(bx.Lanes) != 1 || math.Abs(bx.Lanes[0].X0-left) > 0.01 || math.Abs(bx.Lanes[0].X1-tmaxX(t, p, 3)) > 0.01 {
		t.Errorf("port 3 lane = %+v, want it from the left edge (%v) to the newest sample (%v)", bx.Lanes, left, tmaxX(t, p, 3))
	}

	// A flood of 1500 intermittent toggles of port 1 inside the window, more than a fixed ring of events
	// could hold: the reload still draws every mark.
	var flood []events.Event
	for i := 0; i < 1500; i++ {
		action := "set"
		if i%2 == 1 {
			action = "clear"
		}
		flood = append(flood, faultEv(1, "intermittent", "tach", action, 133+0.04*float64(i)))
	}
	publishTimeline(t, b, 130, 195, flood)
	waitNewest(t, p, 194.9)
	waitPlot(t, p, "the flood marks", `__plot.marksFor(1).flags.length >= 1500`, 30*time.Second)
	before = all()
	if n := len(before[0].Flags); n < 1500 {
		t.Fatalf("port 1 holds %d flags before the reload, want the 1500 of the flood", n)
	}
	reload()
	waitNewest(t, p, 194.9)
	waitPlot(t, p, "the flood marks after the reload", `__plot.marksFor(1).flags.length >= 1500`, 30*time.Second)
	after = all()
	if !reflect.DeepEqual(before, after) {
		t.Errorf("marks after the reload of the flood differ from those before: port 1 had %d flags and %d intervals, has %d and %d",
			len(before[0].Flags), len(before[0].Intervals), len(after[0].Flags), len(after[0].Intervals))
	}
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}

// TestFaultMarksHistoryJoin: fault events that arrive while the history is held are not drawn; after
// the history they are, exactly once: the marks equal the history's plus the held events with a seq above
// the history's.
func TestFaultMarksHistoryJoin(t *testing.T) {
	b := newBench(t)
	publishRun(b, 100, 110, true, false)
	var cut uint64 // the seq the history stops at; set before the history is released
	b.HoldHistory()
	b.SetHistory(func(r control.HistoryRequest) control.HistoryResult {
		_, samples, faults, atStart, from := b.broker.HistoryWithFaults(time.Duration(r.WindowS * float64(time.Second)))
		res := control.HistoryResult{Seq: cut, WindowS: r.WindowS, FaultsAtStart: atStart, FaultsFrom: from, Samples: []events.Event{}, Faults: []events.Event{}}
		for _, e := range samples {
			if e.Seq <= cut {
				res.Samples = append(res.Samples, e)
			}
		}
		for _, e := range faults {
			if e.Seq <= cut {
				res.Faults = append(res.Faults, e)
			}
		}
		if n := len(res.Samples); n > 0 {
			res.T = res.Samples[n-1].T
		}
		return res
	})
	base := newSite(t, b)
	p := openPage(t, base)
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	importPlot(t, p)
	b.waitCalls(t, "History", 1, 10*time.Second)

	// While the history is held: e1 (in the history), e2 and e3 (above its seq, replayed), and a sample.
	b.publish(faultEv(1, "stuck", "mech", "set", 105.5))
	cut = b.publish(faultEv(1, "frozen", "mech", "update", 105.6)) // seq = cut: in the history, not replayed twice
	b.publish(faultEv(2, "degraded", "mech", "set", 108))
	b.publish(faultEv(1, "stuck", "mech", "clear", 109))
	b.publish(sampleEvent(110, false, f64(0.5), f64(900)))
	b.Emit(events.Event{K: "env", ID: "temperature", V: 31.5}, func(st *control.Status) { st.Env.Temperature = 31.5 })
	waitStore(t, p, "env.temperature", 31.5)
	for port := 1; port <= 2; port++ {
		if m := marksOfPort(t, p, port); len(m.Intervals) != 0 || len(m.Flags) != 0 {
			t.Fatalf("port %d has marks %+v while the history is held, want none", port, m)
		}
		if bx := boxesOfPort(t, p, port); len(bx.Lanes) != 0 || len(bx.Flags) != 0 {
			t.Fatalf("port %d draws %+v while the history is held, want nothing", port, bx)
		}
	}

	b.ReleaseHistory()
	waitPlot(t, p, "the marks of both ports", `__plot.marksFor(1).flags.length === 3 && __plot.marksFor(2).flags.length === 1`, 10*time.Second)
	pause(t, 300*time.Millisecond)
	m1 := marksOfPort(t, p, 1)
	wantFlags := []markFlag{
		{T: 105.5, Kind: "stuck", Group: "mech", Action: "set", Label: "STUCK"},
		{T: 105.6, Kind: "frozen", Group: "mech", Action: "update", Label: "FROZE"},
		{T: 109, Kind: "stuck", Group: "mech", Action: "clear", Label: "STUCK"},
	}
	if !reflect.DeepEqual(m1.Flags, wantFlags) {
		t.Errorf("port 1 flags = %+v, want %+v (the history's, then the held event above its seq, none twice)", m1.Flags, wantFlags)
	}
	nine := 109.0
	if len(m1.Intervals) != 1 || m1.Intervals[0].T0 != 105.5 || m1.Intervals[0].T1 == nil || *m1.Intervals[0].T1 != nine {
		t.Errorf("port 1 intervals = %+v, want stuck 105.5..109", m1.Intervals)
	}
	m2 := marksOfPort(t, p, 2)
	if len(m2.Intervals) != 1 || len(m2.Flags) != 1 || m2.Intervals[0].T1 != nil {
		t.Errorf("port 2 marks = %+v, want one open degraded interval and one flag", m2)
	}
	if errs := p.ConsoleErrors(); len(errs) != 0 {
		t.Errorf("console errors: %v", errs)
	}
}
