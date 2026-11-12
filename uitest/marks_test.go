//go:build sil_ui

package uitest

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/zeroflow/esphome-sil/internal/apperr"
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

// markAlpha is the alpha (0..255) of the canvas pixel of port's scope at sec seconds and at the given
// fraction of the plot height from its top; the canvas is transparent where nothing is drawn, so this
// measures what the wash drew there.
func markAlpha(t *testing.T, p *cdptest.Page, port int, sec, frac float64) int {
	t.Helper()
	var a int
	evalPlot(t, p, fmt.Sprintf(`(() => { const u = __plot.scopeFor(%d); const {top, height} = u.bbox;
	  const x = Math.round(u.valToPos(%v, 'x', true)), y = Math.round(top + height * %v);
	  return u.ctx.getImageData(x, y, 1, 1).data[3]; })()`, port, sec, frac), &a)
	return a
}

// TestFaultMarksLanes: mech, tach and plug faults active together give three lane strips stacked at the
// bottom of the plot, mech highest and plug lowest, 6 px high with 2 px between, and the wash where the
// three overlap is denser than where only one is active.
func TestFaultMarksLanes(t *testing.T) {
	b := newBench(t)
	p, _ := openMarks(t, b)
	publishTimeline(t, b, 20, 30, []events.Event{
		faultEv(1, "stuck", "mech", "set", 22),
		faultEv(1, "intermittent", "tach", "set", 24),
		faultEv(1, "unplugged", "plug", "set", 26),
	})
	waitNewest(t, p, 29.9)
	waitPlot(t, p, "three lanes", `__plot.faultMarkBoxes(1).lanes.length === 3`, 10*time.Second)
	bx := boxesOfPort(t, p, 1)
	byGroup := map[string]laneBox{}
	for _, l := range bx.Lanes {
		byGroup[l.Group] = l
		if l.H != 6 {
			t.Errorf("lane %s is %v px high, want 6", l.Group, l.H)
		}
	}
	mech, tach, plug := byGroup["mech"], byGroup["tach"], byGroup["plug"]
	if !(mech.Y < tach.Y && tach.Y < plug.Y) || math.Abs(tach.Y-mech.Y-8) > 0.01 || math.Abs(plug.Y-tach.Y-8) > 0.01 {
		t.Errorf("lanes at y mech %v, tach %v, plug %v, want them 8 px apart (6 px strips, 2 px gaps) from top to bottom", mech.Y, tach.Y, plug.Y)
	}
	var bottom float64
	evalPlot(t, p, `(() => { const {top, height} = __plot.scopeFor(1).bbox; return (top + height) / devicePixelRatio; })()`, &bottom)
	if math.Abs(plug.Y+plug.H-bottom) > 0.01 {
		t.Errorf("the plug lane ends at %v, want the bottom of the plot (%v)", plug.Y+plug.H, bottom)
	}
	if mech.X0 >= tach.X0 || tach.X0 >= plug.X0 || math.Abs(mech.X1-tmaxX(t, p, 1)) > 0.01 {
		t.Errorf("lane x: mech %v..%v, tach %v..%v, plug %v..%v, want each to start at its own set and run to the newest sample", mech.X0, mech.X1, tach.X0, tach.X1, plug.X0, plug.X1)
	}
	one, three := markAlpha(t, p, 1, 23, 0.35), markAlpha(t, p, 1, 27, 0.35)
	if one <= 0 || three <= one+10 {
		t.Errorf("wash alpha %d with one group and %d with three, want the three-group wash clearly denser (0.06 per group)", one, three)
	}
	shoot(t, p, "fault-marks-lanes")
}

// TestFaultMarksFlags: a set draws a filled triangle labelled with the catalog label, an update an
// outlined one with the label, a clear a filled one labelled `{LABEL}×`, all on the top edge of the plot.
func TestFaultMarksFlags(t *testing.T) {
	b := newBench(t)
	p, _ := openMarks(t, b)
	publishTimeline(t, b, 20, 80, []events.Event{
		faultEv(1, "degraded", "mech", "set", 25),
		faultEv(1, "degraded", "mech", "update", 40),
		faultEv(1, "degraded", "mech", "clear", 55),
	})
	waitNewest(t, p, 79.9)
	waitPlot(t, p, "three flags", `__plot.faultMarkBoxes(1).flags.length === 3`, 10*time.Second)
	bx := boxesOfPort(t, p, 1)
	want := []flagBox{
		{Label: "DEGR", LabelDrawn: true, Action: "set", Kind: "degraded"},
		{Label: "DEGR", LabelDrawn: true, Action: "update", Kind: "degraded"},
		{Label: "DEGR×", LabelDrawn: true, Action: "clear", Kind: "degraded"},
	}
	for i, f := range bx.Flags {
		if i < len(want) {
			f.X = 0
			if f != want[i] {
				t.Errorf("flag %d = %+v, want %+v", i, f, want[i])
			}
		}
	}
	// The triangle's centre: solid fault violet for set and clear, empty for the outlined update.
	for i, solid := range []bool{true, false, true} {
		var px [4]int
		evalPlot(t, p, fmt.Sprintf(`(() => { const u = __plot.scopeFor(1); const dpr = devicePixelRatio, x = Math.round(%v * dpr), y = Math.round(u.bbox.top + 3 * dpr);
		  return [...u.ctx.getImageData(x, y, 1, 1).data]; })()`, bx.Flags[i].X), &px)
		isSolid := px[3] > 200 && math.Abs(float64(px[0]-180)) < 8 && math.Abs(float64(px[1]-140)) < 8 && math.Abs(float64(px[2]-255)) < 8
		if solid && !isSolid {
			t.Errorf("flag %d: centre pixel %v, want solid #b48cff", i, px)
		}
		if !solid && px[3] > 60 {
			t.Errorf("flag %d (update): centre pixel %v, want an outline only (at most the faint wash inside)", i, px)
		}
	}
}

// TestFaultMarksFlagOutsideWindow: marks are kept 62 s but the scope shows 60 s. A flag between 60 and 62 s old
// stays in the marks (the join keeps it) and is not drawn: it has no box, so no triangle or label is pinned
// to the left edge of the plot as if it happened at the window start. The newer flag is drawn at its x.
func TestFaultMarksFlagOutsideWindow(t *testing.T) {
	b := newBench(t)
	p, _ := openMarks(t, b)
	// The newest sample is at 89.9 s: the window starts at 29.9 s, the marks are kept from 27.9 s.
	publishTimeline(t, b, 20, 90, []events.Event{
		faultEv(1, "degraded", "mech", "set", 28),
		faultEv(1, "degraded", "mech", "update", 40),
	})
	waitNewest(t, p, 89.9)
	waitPlot(t, p, "both flags kept and the drawn one boxed",
		`__plot.marksFor(1).flags.length === 2 && __plot.faultMarkBoxes(1).flags.length === 1`, 10*time.Second)
	bx := boxesOfPort(t, p, 1)
	if len(bx.Flags) != 1 || bx.Flags[0].Action != "update" {
		t.Fatalf("flag boxes %+v, want only the update flag at 40 s (the set at 28 s is off the window)", bx.Flags)
	}
	var left float64
	evalPlot(t, p, `__plot.scopeFor(1).bbox.left / devicePixelRatio`, &left)
	if bx.Flags[0].X <= left+1 {
		t.Errorf("the update flag is at x %v, want inside the plot (left edge %v)", bx.Flags[0].X, left)
	}
}

// TestFaultMarksMinWidthAndLabels: a set and a clear one sample apart draw a lane box at least 2 px wide at
// the set's x; a replace (clear of FROZE and set of STUCK at one instant) draws both triangles and only the
// STUCK label.
func TestFaultMarksMinWidthAndLabels(t *testing.T) {
	b := newBench(t)
	p, _ := openMarks(t, b)
	publishTimeline(t, b, 20, 80, []events.Event{
		faultEv(2, "tach_dead", "tach", "set", 40.0),
		faultEv(2, "tach_dead", "tach", "clear", 40.1),
		faultEv(1, "frozen", "mech", "set", 30),
		{T: us(45), K: "fault", Port: 1, ID: "frozen", Group: "mech", Action: "clear", Reason: "replaced"},
		faultEv(1, "stuck", "mech", "set", 45),
	})
	waitNewest(t, p, 79.9)
	waitPlot(t, p, "lane and flags", `__plot.faultMarkBoxes(2).lanes.length === 1 && __plot.faultMarkBoxes(1).flags.length === 3`, 10*time.Second)
	l := boxesOfPort(t, p, 2).Lanes[0]
	var wantX float64
	evalPlot(t, p, `__plot.scopeFor(2).valToPos(40, 'x', true) / devicePixelRatio`, &wantX)
	if l.X1-l.X0 < 2-0.01 || math.Abs(l.X0-wantX) > 0.01 {
		t.Errorf("a 100 ms interval draws as lane %+v, want at least 2 px wide from x %v", l, wantX)
	}
	f := boxesOfPort(t, p, 1).Flags
	if len(f) != 3 || f[1].Label != "FROZE×" || f[2].Label != "STUCK" || math.Abs(f[1].X-f[2].X) > 0.01 {
		t.Fatalf("flags = %+v, want FROZE set, FROZE× and STUCK, the last two at one x", f)
	}
	if !f[0].LabelDrawn || f[1].LabelDrawn || !f[2].LabelDrawn {
		t.Errorf("labels drawn = %v %v %v, want FROZE yes, FROZE× no (the replace's new STUCK label wins), STUCK yes", f[0].LabelDrawn, f[1].LabelDrawn, f[2].LabelDrawn)
	}
}

// TestFaultMarksEmptyAndStale: with no fault nothing is drawn for faults; when the link is lost the
// canvas freezes at 0.4 opacity with its marks and draws nothing; after the reconnect the history
// rebuilds the same marks.
func TestFaultMarksEmptyAndStale(t *testing.T) {
	b := newBench(t)
	p, _ := openMarks(t, b)
	publishTimeline(t, b, 20, 30, nil)
	waitNewest(t, p, 29.9)
	if bx := boxesOfPort(t, p, 1); len(bx.Lanes) != 0 || len(bx.Flags) != 0 {
		t.Errorf("boxes with no fault = %+v, want none", bx)
	}
	if a := markAlpha(t, p, 1, 25, 0.35); a != 0 {
		t.Errorf("a pixel of an empty scope has alpha %d, want 0 (nothing drawn for faults)", a)
	}

	b.publish(faultEv(1, "stuck", "mech", "set", 25))
	b.publish(faultEv(1, "stuck", "mech", "clear", 27))
	b.publish(faultEv(1, "degraded", "mech", "set", 28))
	waitPlot(t, p, "the marks drawn", `__plot.faultMarkBoxes(1).flags.length === 3 && __plot.faultMarkBoxes(1).lanes.length === 2`, 10*time.Second)
	marks := marksOfPort(t, p, 1)
	drawn := boxesOfPort(t, p, 1)

	evalPlot(t, p, `(() => { window.__draws = 0; const u = __plot.scopeFor(1), set = u.setData.bind(u);
	  u.setData = (d, r) => { window.__draws++; return set(d, r); }; return true; })()`, nil)
	b.HoldSnapshot()
	b.DropStreams()
	waitText(t, p, "#link", "DISCONNECTED, RETRYING", 5*time.Second)
	waitPlot(t, p, "stale", `document.body.classList.contains('stale')`, 5*time.Second)
	var op string
	evalPlot(t, p, `getComputedStyle(document.querySelector('.scope .plot')).opacity`, &op)
	if op != "0.4" {
		t.Errorf("plot opacity while stale = %s, want 0.4", op)
	}
	evalPlot(t, p, `(__plot.pushFault({t: 29000000, k: 'fault', seq: 99999, port: 1, id: 'degraded', group: 'mech', action: 'clear'}), true)`, nil)
	pause(t, 400*time.Millisecond)
	var draws int
	evalPlot(t, p, `window.__draws`, &draws)
	if draws != 0 || !reflect.DeepEqual(boxesOfPort(t, p, 1), drawn) {
		t.Errorf("while stale the scope was redrawn %d times and its boxes are %+v, want a frozen canvas with %+v", draws, boxesOfPort(t, p, 1), drawn)
	}

	// The reconnect: the history replaces the marks, so the injected clear is gone and the server's remain.
	b.ReleaseSnapshot()
	waitText(t, p, "#link", "LIVE", 10*time.Second)
	waitPlot(t, p, "the marks rebuilt", `__plot.marksFor(1).flags.length === 3 && !document.body.classList.contains('stale')`, 10*time.Second)
	if got := marksOfPort(t, p, 1); !reflect.DeepEqual(got, marks) {
		t.Errorf("marks after the reconnect = %+v, want %+v", got, marks)
	}
}

// TestFaultMarksPruned (soak): 300 set and clear toggles over 600 s of sample time leave only what the
// last 62 s holds, and the structures stay flat while it runs.
func TestFaultMarksPruned(t *testing.T) {
	b := newBench(t)
	p, _ := openMarks(t, b)
	var evs []events.Event
	for i := 0; i < 300; i++ {
		action := "set"
		if i%2 == 1 {
			action = "clear"
		}
		evs = append(evs, faultEv(1, "intermittent", "tach", action, 2+2*float64(i)))
	}
	type sizes struct{ Intervals, Flags int }
	var mid, end sizes
	publishTimeline(t, b, 1, 301, evs[:150])
	waitNewest(t, p, 300.9)
	waitPlot(t, p, "marks at mid run", `__plot.markSizes().flags > 0`, 10*time.Second)
	evalPlot(t, p, `__plot.markSizes()`, &mid)
	publishTimeline(t, b, 301, 601, evs[150:])
	waitNewest(t, p, 600.9)
	waitPlot(t, p, "marks at the end", `__plot.marksFor(1).flags.length > 0`, 10*time.Second)
	evalPlot(t, p, `__plot.markSizes()`, &end)
	for name, s := range map[string]sizes{"mid run": mid, "end": end} {
		if s.Intervals > 20 || s.Flags > 40 || s.Intervals < 10 || s.Flags < 20 {
			t.Errorf("%s: %+v intervals and flags, want about 16 and 31 (the toggles of 62 s)", name, s)
		}
	}
	m := marksOfPort(t, p, 1)
	bound := 600.9 - 62
	for _, iv := range m.Intervals {
		if iv.T0 < bound-1e-9 || (iv.T1 != nil && *iv.T1 < bound-1e-9) {
			t.Errorf("interval %+v is older than the window (%v)", iv, bound)
		}
	}
	for _, f := range m.Flags {
		if f.T < bound-1e-9 {
			t.Errorf("flag %+v is older than the window (%v)", f, bound)
		}
	}
}

// TestFaultMarksManyInOneSample: 18 raw fault events between two consecutive samples (5 toggles of STUCK, a
// FROZE set, two replaces, DEGR update and clear, an INT set) are drawn in full: one interval per
// set-to-clear span, one flag per event in seq order, every lane at least 2 px wide at its own x, newest label
// first, one redraw for the burst, and the same marks after a reload.
func TestFaultMarksManyInOneSample(t *testing.T) {
	b := newBench(t)
	p, base := openMarks(t, b)
	publishTimeline(t, b, 20, 40.1, nil) // samples up to 40.0
	waitNewest(t, p, 40)
	at := func(i int) float64 { return 40.002 + 0.004*float64(i) }
	var burst []events.Event
	for i := 0; i < 10; i++ {
		action := "set"
		if i%2 == 1 {
			action = "clear"
		}
		burst = append(burst, faultEv(1, "stuck", "mech", action, at(i)))
	}
	burst = append(burst,
		faultEv(1, "frozen", "mech", "set", at(10)),
		events.Event{T: us(at(11)), K: "fault", Port: 1, ID: "frozen", Group: "mech", Action: "clear", Reason: "replaced"},
		faultEv(1, "stuck", "mech", "set", at(11)),
		events.Event{T: us(at(12)), K: "fault", Port: 1, ID: "stuck", Group: "mech", Action: "clear", Reason: "replaced"},
		faultEv(1, "degraded", "mech", "set", at(12)),
		faultEv(1, "degraded", "mech", "update", at(13)),
		faultEv(1, "degraded", "mech", "clear", at(14)),
		faultEv(1, "intermittent", "tach", "set", at(15)),
	)
	if len(burst) != 18 {
		t.Fatalf("the burst has %d events, want 18", len(burst))
	}
	evalPlot(t, p, `(() => { window.__draws = 0; const u = __plot.scopeFor(1), set = u.setData.bind(u);
	  u.setData = (d, r) => { window.__draws++; return set(d, r); }; return true; })()`, nil)
	for _, ev := range burst {
		b.publish(ev)
	}
	b.publish(sampleEvent(40.1, false, f64(0.5), f64(900)))
	waitNewest(t, p, 40.1)
	pause(t, 300*time.Millisecond)
	var draws int
	evalPlot(t, p, `window.__draws`, &draws)
	if draws < 1 || draws > 3 {
		t.Errorf("the burst of 18 events and a sample redrew scope 1 %d times, want one redraw for the frame (at most 3), never one per event", draws)
	}
	publishTimeline(t, b, 40.2, 45, nil)
	waitNewest(t, p, 44.9)
	waitPlot(t, p, "all flags drawn", `__plot.faultMarkBoxes(1).flags.length === 18 && __plot.faultMarkBoxes(1).lanes.length === 9`, 10*time.Second)

	m := marksOfPort(t, p, 1)
	type af struct{ Kind, Action string }
	want := []af{}
	for i := 0; i < 10; i++ {
		a := "set"
		if i%2 == 1 {
			a = "clear"
		}
		want = append(want, af{"stuck", a})
	}
	want = append(want, af{"frozen", "set"}, af{"frozen", "clear"}, af{"stuck", "set"}, af{"stuck", "clear"}, af{"degraded", "set"},
		af{"degraded", "update"}, af{"degraded", "clear"}, af{"intermittent", "set"})
	if len(m.Flags) != 18 {
		t.Fatalf("%d flags, want 18 (one per event)", len(m.Flags))
	}
	for i, f := range m.Flags {
		if (af{f.Kind, f.Action}) != want[i] {
			t.Errorf("flag %d = %s %s, want %s %s (seq order)", i, f.Kind, f.Action, want[i].Kind, want[i].Action)
		}
	}
	if m.Flags[11].T != m.Flags[12].T || m.Flags[13].T != m.Flags[14].T || m.Flags[12].T >= m.Flags[13].T {
		t.Errorf("the replaces' clear and set are at %v/%v and %v/%v, want one instant each, in order", m.Flags[11].T, m.Flags[12].T, m.Flags[13].T, m.Flags[14].T)
	}
	closed, open := 0, 0
	for _, iv := range m.Intervals {
		if iv.T1 == nil {
			open++
		} else {
			closed++
		}
	}
	if len(m.Intervals) != 9 || closed != 8 || open != 1 {
		t.Errorf("%d intervals (%d closed, %d open), want 9 (8 closed: 6 STUCK spans, FROZE, DEGR; INT open)", len(m.Intervals), closed, open)
	}
	bx := boxesOfPort(t, p, 1)
	for i, l := range bx.Lanes {
		var wantX float64
		evalPlot(t, p, fmt.Sprintf(`__plot.scopeFor(1).valToPos(%v, 'x', true) / devicePixelRatio`, m.Intervals[i].T0), &wantX)
		if l.X1-l.X0 < 2-0.01 || math.Abs(l.X0-wantX) > 0.01 {
			t.Errorf("lane %d (%s) = %+v, want at least 2 px wide at its own x %v", i, l.Kind, l, wantX)
		}
	}
	drawn := 0
	for _, f := range bx.Flags {
		if f.LabelDrawn {
			drawn++
		}
	}
	if drawn != 1 || !bx.Flags[17].LabelDrawn || bx.Flags[17].Label != "INT" {
		t.Errorf("%d labels drawn, newest %+v; want only the newest (INT) of the overlapping labels, all 18 triangles kept", drawn, bx.Flags[17])
	}

	// A reload: the bench's history holds the same events.
	if err := p.Navigate(within(t, 20*time.Second), base+"/"); err != nil {
		t.Fatal(err)
	}
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	importPlot(t, p)
	waitCatalog(t, p)
	waitPlot(t, p, "the marks after the reload", `__plot.marksFor(1).flags.length === 18`, 15*time.Second)
	if got := marksOfPort(t, p, 1); !reflect.DeepEqual(got, m) {
		t.Errorf("marks after the reload differ:\n got  %+v\n want %+v", got, m)
	}
}

// TestFaultMarksCatalogFallback: when the catalog could not be loaded, flags are labelled with the kind
// uppercased and the lanes follow the groups seen in the events (two groups: two lanes, the last on the
// bottom edge).
func TestFaultMarksCatalogFallback(t *testing.T) {
	b := newBench(t)
	b.FailNext("faults", apperr.Infra("internal", "no catalog today", nil))
	base := newSite(t, b)
	p := openPage(t, base)
	waitText(t, p, "#link", "LIVE", 15*time.Second)
	importPlot(t, p)
	waitText(t, p, "#message", "no catalog today", 10*time.Second)
	publishTimeline(t, b, 20, 60, []events.Event{
		faultEv(1, "stuck", "mech", "set", 25),
		faultEv(1, "intermittent", "tach", "set", 45),
	})
	waitNewest(t, p, 59.9)
	waitPlot(t, p, "flags and lanes", `__plot.faultMarkBoxes(1).flags.length === 2 && __plot.faultMarkBoxes(1).lanes.length === 2`, 10*time.Second)
	bx := boxesOfPort(t, p, 1)
	if bx.Flags[0].Label != "STUCK" || bx.Flags[1].Label != "INTERMITTENT" {
		t.Errorf("flag labels = %q %q, want the kinds uppercased", bx.Flags[0].Label, bx.Flags[1].Label)
	}
	var bottom float64
	evalPlot(t, p, `(() => { const {top, height} = __plot.scopeFor(1).bbox; return (top + height) / devicePixelRatio; })()`, &bottom)
	l0, l1 := bx.Lanes[0], bx.Lanes[1]
	if l0.Group != "mech" || l1.Group != "tach" || math.Abs(l1.Y+l1.H-bottom) > 0.01 || math.Abs(l1.Y-l0.Y-8) > 0.01 {
		t.Errorf("lanes %+v and %+v, want mech above tach with the tach lane on the bottom edge (%v)", l0, l1, bottom)
	}
}
