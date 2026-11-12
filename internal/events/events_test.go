package events

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func drain(s *Sub, n int) []Event {
	var out []Event
	for i := 0; i < n; i++ {
		select {
		case ev, ok := <-s.C():
			if !ok {
				return out
			}
			out = append(out, ev)
		default:
			return out
		}
	}
	return out
}

func TestPublishAssignsIncreasingSeq(t *testing.T) {
	b := NewBroker()
	for want := uint64(1); want <= 3; want++ {
		if got := b.Publish(Event{K: "duty"}); got != want {
			t.Fatalf("Publish #%d returned seq %d", want, got)
		}
	}
	if b.Seq() != 3 {
		t.Fatalf("Seq() = %d, want 3", b.Seq())
	}
	s, err := b.Subscribe(nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Start() != 3 {
		t.Fatalf("Start() = %d, want 3 (the seq at the moment of subscription)", s.Start())
	}
	b.Publish(Event{K: "duty", V: 1.0})
	ev := <-s.C()
	if ev.Seq != 4 || ev.K != "duty" {
		t.Fatalf("got %+v, want seq 4 duty", ev)
	}
}

func TestSlowSubscriberNeverBlocksAndLagsOnce(t *testing.T) {
	b := newBroker(4)
	slow, _ := b.Subscribe(nil)
	fast, _ := b.Subscribe(nil)
	for i := 0; i < 4; i++ {
		b.Publish(Event{K: "duty"})
		<-fast.C()
	}
	// slow never read: its buffer (4) is full. Five more are dropped; Publish must not block.
	for i := 0; i < 5; i++ {
		b.Publish(Event{K: "rpm"})
		<-fast.C()
	}
	if got := drain(slow, 2); len(got) != 2 || got[0].Seq != 1 || got[1].Seq != 2 {
		t.Fatalf("drained %+v, want the first two events", got)
	}
	// Room for two (the lagged marker and the event): 4 buffered, 2 read, 2 free.
	b.Publish(Event{K: "button", ID: "usr1", V: true}) // seq 10
	rest := drain(slow, 10)
	if len(rest) != 4 {
		t.Fatalf("got %d events after the drain, want 2 buffered + lagged + event: %+v", len(rest), rest)
	}
	if rest[2].K != "lagged" || rest[2].Dropped != 5 {
		t.Fatalf("rest[2] = %+v, want one lagged marker with dropped 5", rest[2])
	}
	if rest[3].K != "button" || rest[3].Seq != 10 {
		t.Fatalf("rest[3] = %+v, want the button event seq 10 right after the marker", rest[3])
	}
	if !(rest[1].Seq < rest[2].Seq && rest[2].Seq < rest[3].Seq) {
		t.Fatalf("seqs must keep increasing across the marker: %+v", rest)
	}
}

func TestKindFilterNeverDropsLagged(t *testing.T) {
	b := newBroker(2)
	s, err := b.Subscribe([]string{"duty"})
	if err != nil {
		t.Fatal(err)
	}
	b.Publish(Event{K: "rpm"})
	b.Publish(Event{K: "leds"})
	if got := drain(s, 5); len(got) != 0 {
		t.Fatalf("filtered kinds were delivered: %+v", got)
	}
	b.Publish(Event{K: "duty"})
	b.Publish(Event{K: "duty"})
	b.Publish(Event{K: "duty"}) // dropped (buffer 2)
	got := drain(s, 5)
	if len(got) != 2 || got[0].K != "duty" || got[1].K != "duty" {
		t.Fatalf("got %+v, want two duty events", got)
	}
	b.Publish(Event{K: "duty"})
	got = drain(s, 5)
	if len(got) != 2 || got[0].K != "lagged" || got[0].Dropped != 1 || got[1].K != "duty" {
		t.Fatalf("got %+v, want lagged(1) then duty", got)
	}
}

func TestUnknownKind(t *testing.T) {
	if k := UnknownKind([]string{"duty", "nope", "x"}); k != "nope" {
		t.Fatalf("UnknownKind = %q, want nope", k)
	}
	if k := UnknownKind(Kinds); k != "" {
		t.Fatalf("UnknownKind(Kinds) = %q, want none", k)
	}
	b := NewBroker()
	if _, err := b.Subscribe([]string{"nope"}); err == nil {
		t.Fatal("Subscribe accepted an unknown kind")
	}
}

func TestCloseClosesSubscribers(t *testing.T) {
	b := NewBroker()
	s1, _ := b.Subscribe(nil)
	s2, _ := b.Subscribe(nil)
	b.Publish(Event{K: "duty"})
	b.Close()
	b.Close() // idempotent
	for _, s := range []*Sub{s1, s2} {
		if ev, ok := <-s.C(); !ok || ev.K != "duty" {
			t.Fatalf("a buffered event must survive Close: %+v %v", ev, ok)
		}
		if _, ok := <-s.C(); ok {
			t.Fatal("channel still open after Close")
		}
	}
	if _, err := b.Subscribe(nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("Subscribe after Close: %v, want ErrClosed", err)
	}
	b.Publish(Event{K: "duty"}) // must not panic
	s1.Close()                  // after Broker.Close: no-op
}

func TestSubscriberCap(t *testing.T) {
	b := NewBroker()
	var subs []*Sub
	for i := 0; i < MaxSubscribers; i++ {
		s, err := b.Subscribe(nil)
		if err != nil {
			t.Fatalf("subscriber %d: %v", i+1, err)
		}
		subs = append(subs, s)
	}
	if _, err := b.Subscribe(nil); !errors.Is(err, ErrTooMany) {
		t.Fatalf("the %dth Subscribe: %v, want ErrTooMany", MaxSubscribers+1, err)
	}
	subs[3].Close()
	subs[3].Close() // twice is fine
	if _, ok := <-subs[3].C(); ok {
		t.Fatal("a closed subscriber's channel is still open")
	}
	if _, err := b.Subscribe(nil); err != nil {
		t.Fatalf("Subscribe after a slot was freed: %v", err)
	}
}

func TestConcurrentUse(t *testing.T) {
	b := NewBroker()
	var wg sync.WaitGroup
	for p := 0; p < 4; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				b.Publish(Event{K: "rpm", Port: 1, V: float64(i)})
			}
		}()
	}
	for c := 0; c < 4; c++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				s, err := b.Subscribe([]string{"rpm"})
				if err != nil {
					continue
				}
				drain(s, 10)
				s.Close()
			}
		}()
	}
	wg.Wait()
	if b.Seq() != 8000 {
		t.Fatalf("Seq() = %d, want 8000", b.Seq())
	}
}

// sampleEvent is a sample at t microseconds, the way the engine builds one.
func sampleEvent(t int64) Event {
	return Event{T: t, K: SampleKind, V: []Sample{{Port: 1}}}
}

func TestSampleRing(t *testing.T) {
	b := NewBroker()
	for i := 1; i <= 5000; i++ {
		b.Publish(sampleEvent(int64(i) * 100_000))
		if i%7 == 0 {
			b.Publish(Event{T: int64(i) * 100_000, K: "duty", Port: 1, V: 0.5}) // never enters the ring
		}
	}
	seq, got := b.History(0)
	if len(got) != HistoryCap || HistoryCap != 3000 {
		t.Fatalf("History holds %d samples, want %d (HistoryCap 3000)", len(got), HistoryCap)
	}
	if seq != b.Seq() {
		t.Fatalf("History seq = %d, want the broker's %d", seq, b.Seq())
	}
	for i, ev := range got {
		if ev.K != SampleKind {
			t.Fatalf("entry %d is a %q event, want only samples", i, ev.K)
		}
		if i > 0 && ev.Seq <= got[i-1].Seq {
			t.Fatalf("seq not increasing at %d: %d after %d", i, ev.Seq, got[i-1].Seq)
		}
	}
	if first, last := got[0].T, got[len(got)-1].T; first != 2001*100_000 || last != 5000*100_000 {
		t.Fatalf("ring spans t %d..%d, want the newest 3000 (2001..5000 x 100 ms): the oldest were not dropped", first, last)
	}

	_, win := b.History(2 * time.Second)
	if len(win) != 21 { // the newest and the 20 before it, all within 2 s of it
		t.Fatalf("History(2s) = %d samples, want 21", len(win))
	}
	if newest := got[len(got)-1].T; win[0].T < newest-2_000_000 || win[len(win)-1].T != newest {
		t.Fatalf("History(2s) spans %d..%d, want within 2 s of %d", win[0].T, win[len(win)-1].T, newest)
	}

	// The result is a copy: editing it leaves the ring alone.
	got[0].K = "mutated"
	if _, again := b.History(0); again[0].K != SampleKind {
		t.Fatal("History returned the ring's own storage")
	}
}

func TestHistoryEmptyRing(t *testing.T) {
	b := NewBroker()
	b.Publish(Event{K: "duty"})
	seq, got := b.History(time.Second)
	if seq != 1 || got == nil || len(got) != 0 {
		t.Fatalf("History on an empty ring = %d, %#v, want seq 1 and an empty non-nil slice", seq, got)
	}
}

func TestDefaultSubscriptionExcludesSample(t *testing.T) {
	b := NewBroker()
	all, _ := b.Subscribe(nil)
	some, _ := b.Subscribe([]string{"duty", "rpm"})
	opt, _ := b.Subscribe([]string{SampleKind})
	b.Publish(sampleEvent(1))
	b.Publish(Event{T: 2, K: "duty", Port: 1, V: 1.0})
	if got := drain(all, 5); len(got) != 1 || got[0].K != "duty" {
		t.Fatalf("a default subscription got %+v, want only the duty event (sample is opt-in)", got)
	}
	if got := drain(some, 5); len(got) != 1 || got[0].K != "duty" {
		t.Fatalf("a duty,rpm subscription got %+v, want only the duty event", got)
	}
	if got := drain(opt, 5); len(got) != 1 || got[0].K != SampleKind {
		t.Fatalf("a sample subscription got %+v, want only the sample", got)
	}
}

func TestUnknownKindAcceptsSample(t *testing.T) {
	if k := UnknownKind([]string{"duty", SampleKind}); k != "" {
		t.Fatalf("UnknownKind rejected %q", k)
	}
	if k := UnknownKind([]string{"sample", "nope"}); k != "nope" {
		t.Fatalf("UnknownKind = %q, want nope", k)
	}
	for _, k := range Kinds {
		if k == SampleKind {
			t.Fatal("Kinds lists sample; it must stay the default set")
		}
	}
	b := NewBroker()
	s, err := b.Subscribe([]string{SampleKind})
	if err != nil {
		t.Fatalf("Subscribe(sample): %v", err)
	}
	s.Close()
}

// An hour of samples at 10 Hz leaves exactly the newest 3000: memory stays flat.
func TestHistorySoak(t *testing.T) {
	b := NewBroker()
	for i := 1; i <= 36000; i++ {
		b.Publish(sampleEvent(int64(i) * 100_000))
	}
	_, got := b.History(0)
	if len(got) != 3000 {
		t.Fatalf("after one hour the ring holds %d samples, want exactly 3000", len(got))
	}
	if got[0].T != 33001*100_000 || got[2999].T != 36000*100_000 {
		t.Fatalf("ring spans %d..%d, want the last 5 minutes", got[0].T, got[2999].T)
	}
}

func TestEventGapAndReasonJSON(t *testing.T) {
	raw, err := json.Marshal(Event{T: 1, K: SampleKind, Gap: true})
	if err != nil || !strings.Contains(string(raw), `"gap":true`) {
		t.Fatalf("a gap sample marshals as %s (%v), want gap:true", raw, err)
	}
	raw, _ = json.Marshal(Event{T: 1, K: SampleKind})
	if strings.Contains(string(raw), "gap") || strings.Contains(string(raw), "reason") {
		t.Fatalf("an ordinary event marshals as %s, want no gap and no reason member", raw)
	}
	raw, _ = json.Marshal(Event{T: 1, K: "button", ID: "usr1", V: false, Reason: "max_hold"})
	if !strings.Contains(string(raw), `"reason":"max_hold"`) || !strings.Contains(string(raw), `"v":false`) {
		t.Fatalf("a max-hold release marshals as %s, want reason max_hold and v false", raw)
	}
}

// fhOracle is the brute-force reference of the fault history tests: it keeps every fault event and
// every sample time ever published, and answers a window with a plain fold over all of them, never
// folding anything away (D-19: the broker's answer must equal it for every window).
type fhOracle struct {
	b       *Broker
	faults  []Event
	samples []int64
}

func newFHOracle(b *Broker) *fhOracle { return &fhOracle{b: b} }

func (o *fhOracle) sample(t int64) {
	o.b.Publish(sampleEvent(t))
	o.samples = append(o.samples, t)
}

func (o *fhOracle) fault(t int64, port int, id, action string, params map[string]float64) {
	ev := Event{T: t, K: FaultEventKind, Port: port, ID: id, Group: "mech", Action: action, V: params}
	ev.Seq = o.b.Publish(ev)
	o.faults = append(o.faults, ev)
}

// start is the window start the broker must report for window.
func (o *fhOracle) start(window time.Duration) int64 {
	if len(o.samples) == 0 {
		return 0
	}
	if window > FaultRetention {
		window = FaultRetention
	}
	if window <= 0 {
		oldest := len(o.samples) - HistoryCap
		if oldest < 0 {
			oldest = 0
		}
		return o.samples[oldest]
	}
	return o.samples[len(o.samples)-1] - window.Microseconds()
}

// want folds every published fault event: faults(c) is every event with t >= c, atStart(c) the
// latest set or update of each fault active over the events with t < c, sorted by seq.
func (o *fhOracle) want(c int64) (faults, atStart []Event) {
	faults, atStart = []Event{}, []Event{}
	active := map[faultKey]Event{}
	for _, ev := range o.faults {
		if ev.T >= c {
			faults = append(faults, ev)
			continue
		}
		foldFault(active, ev)
	}
	for _, ev := range active {
		atStart = append(atStart, ev)
	}
	sort.Slice(atStart, func(i, j int) bool { return atStart[i].Seq < atStart[j].Seq })
	return faults, atStart
}

// check asks the broker for window and requires exactly the oracle's answer.
func (o *fhOracle) check(t *testing.T, window time.Duration) (samples []Event) {
	t.Helper()
	seq, samples, faults, atStart, from := o.b.HistoryWithFaults(window)
	c := o.start(window)
	if from != c {
		t.Fatalf("window %v: from = %d, want the window start %d", window, from, c)
	}
	wf, wa := o.want(c)
	if !reflect.DeepEqual(faults, wf) {
		t.Fatalf("window %v: faults differ from the oracle: got %d events, want %d\n got %v\nwant %v", window, len(faults), len(wf), head(faults), head(wf))
	}
	if !reflect.DeepEqual(atStart, wa) {
		t.Fatalf("window %v: faults_at_start differ from the oracle:\n got %v\nwant %v", window, atStart, wa)
	}
	if seq != o.b.Seq() {
		t.Fatalf("window %v: seq %d, broker seq %d", window, seq, o.b.Seq())
	}
	return samples
}

// head shortens a long event list for a failure message.
func head(evs []Event) []Event {
	if len(evs) > 6 {
		return evs[:6]
	}
	return evs
}

// ids is the "port/kind@t" of each event, for readable assertions.
func ids(evs []Event) []string {
	out := []string{}
	for _, ev := range evs {
		out = append(out, fmt.Sprintf("%d/%s/%s@%d", ev.Port, ev.ID, ev.Action, ev.T/1_000_000))
	}
	return out
}

const sec = int64(1_000_000)

func TestFaultHistoryWindow(t *testing.T) {
	b := NewBroker()
	o := newFHOracle(b)
	// Samples every 100 ms for t = 0..100 s; the fault events sit between samples, in t order.
	for i := int64(0); i <= 1000; i++ {
		ts := i * 100_000
		o.sample(ts)
		switch ts {
		case 10 * sec:
			o.fault(ts, 1, "stuck", "set", map[string]float64{})
		case 50 * sec:
			o.fault(ts, 1, "stuck", "clear", map[string]float64{})
		case 70 * sec:
			o.fault(ts, 2, "degraded", "set", map[string]float64{"factor": 0.5})
		}
	}
	cases := []struct {
		window         time.Duration
		from           int64
		faults, atStrt []string
	}{
		{60 * time.Second, 40 * sec, []string{"1/stuck/clear@50", "2/degraded/set@70"}, []string{"1/stuck/set@10"}},
		{20 * time.Second, 80 * sec, []string{}, []string{"2/degraded/set@70"}},
		{0, 0, []string{"1/stuck/set@10", "1/stuck/clear@50", "2/degraded/set@70"}, []string{}},
	}
	for _, c := range cases {
		_, _, faults, atStart, from := b.HistoryWithFaults(c.window)
		if from != c.from {
			t.Errorf("window %v: from %d, want %d", c.window, from, c.from)
		}
		if got := ids(faults); !reflect.DeepEqual(got, c.faults) {
			t.Errorf("window %v: faults %v, want %v", c.window, got, c.faults)
		}
		if got := ids(atStart); !reflect.DeepEqual(got, c.atStrt) {
			t.Errorf("window %v: faults_at_start %v, want %v", c.window, got, c.atStrt)
		}
		o.check(t, c.window)
	}
	if got := b.faultHead; got != 0 {
		t.Errorf("%d events folded in a 100 s run, want none", got)
	}
}

// TestFaultHistoryExact is D-19 as amended: every window the API accepts gets exactly what a
// brute-force fold of every fault event ever published gives, with deep equality, however many events
// there were.
func TestFaultHistoryExact(t *testing.T) {
	b := NewBroker()
	o := newFHOracle(b)
	type step struct {
		t      int64
		port   int
		id     string
		action string
		params map[string]float64
	}
	steps := []step{
		{1 * sec, 2, "degraded", "set", map[string]float64{"factor": 0.5}},
		{50 * sec, 1, "stuck", "set", map[string]float64{}},
		{90 * sec, 3, "tach_dead", "set", map[string]float64{}},
		{99 * sec, 3, "tach_dead", "clear", map[string]float64{}},
	}
	for i := int64(0); i < 3000; i++ {
		action := "set"
		if i%2 == 1 {
			action = "clear"
		}
		steps = append(steps, step{250*sec + i*20_000, 1, "intermittent", action, map[string]float64{"period_s": 2}})
	}
	steps = append(steps, step{395 * sec, 1, "stuck", "clear", map[string]float64{}})
	if len(steps) != 3005 {
		t.Fatalf("script has %d events, want 3005", len(steps))
	}
	next := 0
	for i := int64(0); i <= 4000; i++ {
		ts := i * 100_000
		o.sample(ts)
		// The events of this 100 ms slot follow the sample, like the engine's.
		for next < len(steps) && steps[next].t < ts+100_000 {
			s := steps[next]
			o.fault(s.t, s.port, s.id, s.action, s.params)
			next++
		}
	}
	if next != len(steps) {
		t.Fatalf("published %d of %d script events", next, len(steps))
	}

	// c = the window start; the comment names what the window start lands on.
	windows := []struct {
		name   string
		window time.Duration
		from   int64
	}{
		{"W0", 0, 100_100_000},
		{"W1", 150 * time.Second, 250 * sec},
		{"W2", 300 * time.Second, 100 * sec},
		{"W3", 5 * time.Second, 395 * sec},
		{"W4", 4 * time.Second, 396 * sec},
		{"W5", 120 * time.Second, 280 * sec},
		{"W6", 119990 * time.Millisecond, 280_010_000},
		{"W7", 600 * time.Second, 100 * sec},
	}
	for _, w := range windows {
		t.Run(w.name, func(t *testing.T) {
			samples := o.check(t, w.window)
			_, _, faults, atStart, from := b.HistoryWithFaults(w.window)
			if from != w.from {
				t.Fatalf("from = %d, want %d", from, w.from)
			}
			if len(samples) == 0 {
				t.Fatal("no samples")
			}
			switch w.name {
			case "W0", "W7":
				if samples[0].T != 100_100_000 {
					t.Errorf("first sample t = %d, want 100.1 s", samples[0].T)
				}
			}
			switch w.name {
			case "W1":
				if len(faults) != 3001 || faults[0].T != 250*sec || faults[0].Action != "set" {
					t.Errorf("faults: %d events, first %+v; want all 3000 toggles and the stuck clear", len(faults), faults[0])
				}
				if got := ids(atStart); !reflect.DeepEqual(got, []string{"2/degraded/set@1", "1/stuck/set@50"}) {
					t.Errorf("atStart %v", got)
				}
			case "W2":
				if got := ids(atStart); !reflect.DeepEqual(got, []string{"2/degraded/set@1", "1/stuck/set@50"}) {
					t.Errorf("atStart %v", got)
				}
				for _, ev := range faults {
					if ev.ID == "tach_dead" {
						t.Errorf("folded event %+v is in faults", ev)
					}
				}
			case "W3":
				if n := len(faults); n == 0 || faults[n-1].ID != "stuck" || faults[n-1].Action != "clear" {
					t.Errorf("the stuck clear at the window start is not the last fault: %v", head(faults))
				}
			case "W4":
				if len(faults) != 0 {
					t.Errorf("faults %v, want none", ids(faults))
				}
				if got := ids(atStart); !reflect.DeepEqual(got, []string{"2/degraded/set@1"}) {
					t.Errorf("atStart %v, want degraded only", got)
				}
			case "W5":
				if faults[0].T != 280*sec || faults[0].Action != "set" {
					t.Errorf("first fault %+v, want the set at 280 s", faults[0])
				}
				for _, ev := range atStart {
					if ev.ID == "intermittent" {
						t.Errorf("intermittent is active at 280 s, it was cleared just before: %+v", ev)
					}
				}
			case "W6":
				var found bool
				for _, ev := range atStart {
					if ev.ID == "intermittent" && ev.T == 280*sec {
						found = true
					}
				}
				if !found || len(atStart) != 3 {
					t.Errorf("atStart %v, want degraded, stuck and the intermittent set of 280 s", ids(atStart))
				}
			}
		})
	}

	// Retention by time: nothing before the 100 s cutoff is retained, the base holds one entry per
	// active (port, kind), and no event was dropped by count.
	b.mu.Lock()
	defer b.mu.Unlock()
	retained := b.faults[b.faultHead:]
	for _, ev := range retained {
		if ev.T < 100*sec {
			t.Errorf("retained event %+v is before the cutoff", ev)
		}
	}
	folded := 0
	for _, ev := range o.faults {
		if ev.T < 100*sec {
			folded++
		}
	}
	if folded != 4 || len(retained)+folded != 3005 {
		t.Errorf("retained %d + folded %d, want 3001 + 4 = 3005 published", len(retained), folded)
	}
	if len(b.faultBase) != 2 {
		t.Errorf("base holds %d entries, want degraded on port 2 and stuck on port 1", len(b.faultBase))
	}
	for _, k := range []faultKey{{2, "degraded"}, {1, "stuck"}} {
		if _, ok := b.faultBase[k]; !ok {
			t.Errorf("base lacks %+v", k)
		}
	}
}

func TestFaultHistoryRetentionByTime(t *testing.T) {
	b := NewBroker()
	o := newFHOracle(b)
	o.sample(0)
	o.fault(1*sec, 1, "stuck", "set", map[string]float64{})
	for i := int64(1); i <= 6000; i++ { // 600 s of samples
		o.sample(i * 100_000)
	}
	for _, w := range []time.Duration{1, 60, 300} {
		_, _, faults, atStart, _ := b.HistoryWithFaults(w * time.Second)
		if len(faults) != 0 || len(atStart) != 1 || atStart[0].ID != "stuck" {
			t.Errorf("window %ds: faults %v atStart %v, want the stuck set from the base", w, ids(faults), ids(atStart))
		}
		o.check(t, w*time.Second)
	}

	// A restart gap: no samples for 30 s of sim time while fault events are published inside it,
	// then the samples resume. The cutoff still never decreases and every window stays exact.
	o.fault(601*sec, 2, "degraded", "set", map[string]float64{"factor": 0.5})
	o.fault(615*sec, 1, "stuck", "clear", map[string]float64{})
	o.fault(629*sec, 3, "tach_dead", "set", map[string]float64{})
	for i := int64(6300); i <= 8000; i++ {
		o.sample(i * 100_000)
		if i == 7000 {
			o.fault(700*sec, 3, "tach_dead", "clear", map[string]float64{})
		}
	}
	for _, w := range []time.Duration{0, time.Second, 10 * time.Second, 45 * time.Second, 100 * time.Second, 150 * time.Second, 199 * time.Second, 200 * time.Second, 300 * time.Second, 301 * time.Second} {
		o.check(t, w)
	}
}

// An event exactly at the fold cutoff is not folded: the 300 s window starts at the cutoff and
// must still list it.
func TestFaultHistoryEventAtTheCutoff(t *testing.T) {
	b := NewBroker()
	o := newFHOracle(b)
	for i := int64(0); i <= 4000; i++ { // 400 s: the cutoff ends at 100 s
		o.sample(i * 100_000)
		if i == 1000 {
			o.fault(100*sec, 1, "stuck", "set", map[string]float64{})
		}
	}
	o.check(t, 300*time.Second)
	_, _, faults, atStart, from := b.HistoryWithFaults(300 * time.Second)
	if from != 100*sec || len(faults) != 1 || len(atStart) != 0 {
		t.Fatalf("from %d faults %v atStart %v, want the set at 100 s in faults only", from, ids(faults), ids(atStart))
	}
}

func TestFaultHistoryCap(t *testing.T) {
	b := NewBroker()
	b.faultMax = 64
	o := newFHOracle(b)
	for i := int64(0); i <= 100; i++ { // 10 s
		o.sample(i * 100_000)
	}
	at := int64(9 * sec)
	pub := func(port int, id, action string) {
		o.fault(at, port, id, action, map[string]float64{})
		at += 1000
	}
	for i := 0; i < 63; i++ {
		pub(i%4+1, fmt.Sprintf("k%d", i), "set")
	}
	if !b.FaultRoom(1) || b.FaultRoom(2) {
		t.Fatalf("with 63 of 64 retained, FaultRoom(1) = %v (want true), FaultRoom(2) = %v (want false)", b.FaultRoom(1), b.FaultRoom(2))
	}
	pub(1, "k63", "set")
	if b.FaultRoom(1) {
		t.Fatal("FaultRoom(1) is true with 64 of 64 retained")
	}
	// Clears are not refused by the broker: they are recorded past the cap and nothing is folded early.
	for i := 0; i < 30; i++ {
		pub(i%4+1, fmt.Sprintf("k%d", i), "clear")
	}
	if n := len(b.faults) - b.faultHead; n != 94 {
		t.Fatalf("%d events retained, want all 94 (more than the cap of 64)", n)
	}
	if len(b.faultBase) != 0 {
		t.Fatalf("base holds %d entries, nothing is due to fold", len(b.faultBase))
	}
	o.check(t, 0)
	o.check(t, 5*time.Second)
	o.check(t, 10*time.Second)
	// 300 s more of samples: the events at 9 s leave the retention and the room is back.
	for i := int64(101); i <= 3200; i++ {
		o.sample(i * 100_000)
	}
	if n := len(b.faults) - b.faultHead; n != 0 || !b.FaultRoom(1) || !b.FaultRoom(64) || b.FaultRoom(65) {
		t.Fatalf("after the retention passed: %d retained, FaultRoom(1)=%v (want 0, true)", n, b.FaultRoom(1))
	}
	if len(b.faultBase) != 34 {
		t.Fatalf("base holds %d faults, want the 34 still active", len(b.faultBase))
	}
	for _, w := range []time.Duration{0, time.Second, 300 * time.Second} {
		o.check(t, w)
	}
}

func TestFaultHistorySeq(t *testing.T) {
	b := NewBroker()
	o := newFHOracle(b)
	o.sample(0)
	o.fault(1*sec, 3, "stuck", "set", map[string]float64{})
	o.fault(2*sec, 1, "degraded", "set", map[string]float64{"factor": 0.5})
	o.fault(3*sec, 2, "tach_dead", "set", map[string]float64{})
	o.fault(4*sec, 3, "stuck", "update", map[string]float64{"x": 1}) // moves port 3 behind the others
	o.sample(5 * sec)
	seq, _, faults, atStart, _ := b.HistoryWithFaults(500 * time.Millisecond)
	for _, l := range [][]Event{faults, atStart} {
		for i, ev := range l {
			if ev.Seq > seq {
				t.Errorf("event seq %d is above the returned seq %d", ev.Seq, seq)
			}
			if i > 0 && l[i-1].Seq >= ev.Seq {
				t.Errorf("list not in seq order: %v", ids(l))
			}
		}
	}
	if got, want := ids(atStart), []string{"1/degraded/set@2", "2/tach_dead/set@3", "3/stuck/update@4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("atStart %v, want %v (by seq, not by port)", got, want)
	}
	if len(faults) != 0 {
		t.Errorf("faults %v, want none (the window starts at 4.5 s)", ids(faults))
	}
	o.check(t, 500*time.Millisecond)
	o.check(t, 2*time.Second)
}

func TestFaultHistoryNeverNil(t *testing.T) {
	b := NewBroker()
	for _, w := range []time.Duration{0, time.Second, 60 * time.Second} {
		_, samples, faults, atStart, from := b.HistoryWithFaults(w)
		if samples == nil || faults == nil || atStart == nil || len(faults) != 0 || len(atStart) != 0 || from != 0 {
			t.Errorf("empty broker, window %v: %v %v %v from %d, want empty non-nil lists and from 0", w, samples, faults, atStart, from)
		}
	}
	b.Publish(sampleEvent(100_000))
	b.Publish(sampleEvent(200_000))
	for _, w := range []time.Duration{0, time.Second, 60 * time.Second} {
		_, samples, faults, atStart, _ := b.HistoryWithFaults(w)
		if samples == nil || faults == nil || atStart == nil || len(faults) != 0 || len(atStart) != 0 {
			t.Errorf("samples only, window %v: faults %v atStart %v, want empty non-nil lists", w, faults, atStart)
		}
	}
	// A cleared fault leaves nothing in atStart either.
	b.Publish(Event{T: 150_000, K: FaultEventKind, Port: 1, ID: "stuck", Action: "set", V: map[string]float64{}})
	b.Publish(Event{T: 160_000, K: FaultEventKind, Port: 1, ID: "stuck", Action: "clear", V: map[string]float64{}})
	_, _, faults, atStart, _ := b.HistoryWithFaults(0)
	if len(faults) != 2 || atStart == nil || len(atStart) != 0 {
		t.Errorf("faults %v atStart %v", ids(faults), atStart)
	}
}

func TestFaultEventJSON(t *testing.T) {
	enc := func(ev Event) map[string]any {
		raw, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	keys := func(m map[string]any) []string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return ks
	}
	m := enc(Event{T: 5, K: FaultEventKind, Seq: 2, Port: 1, ID: "stuck", Group: "mech", Action: "set", V: map[string]float64{}})
	if got, want := keys(m), []string{"action", "group", "id", "k", "port", "seq", "t", "v"}; !reflect.DeepEqual(got, want) {
		t.Errorf("keys %v, want %v (no reason when unset)", got, want)
	}
	if v, ok := m["v"].(map[string]any); !ok || len(v) != 0 {
		t.Errorf("v = %#v, want {}", m["v"])
	}
	m = enc(Event{T: 5, K: FaultEventKind, Seq: 3, Port: 2, ID: "intermittent", Group: "tach", Action: "clear", Reason: "engine_stopped", V: map[string]float64{"period_s": 2}})
	if m["reason"] != "engine_stopped" || m["k"] != "fault" || m["action"] != "clear" || m["group"] != "tach" {
		t.Errorf("event %v", m)
	}
	if v, _ := m["v"].(map[string]any); v["period_s"] != float64(2) {
		t.Errorf("v = %#v, want the params", m["v"])
	}
}
