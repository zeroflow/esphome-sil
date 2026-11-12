// Package events is the supervisor-owned broker behind `sil watch`: the engine publishes typed
// change events, every watcher gets its own bounded queue, and nobody ever blocks the engine.
//
// The broker lives as long as the instance, not as long as one simulator engine, so a stream
// survives `sil sim restart` (the new engine publishes into the same broker). Event names and
// fields are internal while the project is 0.x (D-12).
package events

import (
	"errors"
	"sort"
	"sync"
	"time"
)

const (
	// MaxSubscribers is how many streams one instance serves at once.
	MaxSubscribers = 16
	// SubscriberBuffer is the size of each subscriber's queue.
	SubscriberBuffer = 1024
)

// Kinds are the change events the engine and the supervisor publish. The stream also carries
// snapshot, lagged and stopped lines, which are not kinds a watcher can select.
var Kinds = []string{"duty", "rpm", "tach", "load", "state", "fan", "button", "env", "leds", "firmware", "sim", "fault"}

// SampleKind is the plot sample: every 100 ms of sim time one event carries the duty and rpm of
// every port. It is not in Kinds because it is opt-in: a subscription without kinds never gets it
// (10 events a second would drown every other line), one that names it does. Samples also fill the
// history ring behind Broker.History.
const SampleKind = "sample"

// HistoryCap is how many sample events the broker keeps: 5 minutes at 10 Hz.
const HistoryCap = 3000

// FaultEventKind is the kind of a fault event (it is also in Kinds).
const FaultEventKind = "fault"

// FaultRetention is how long the broker keeps fault events, in sim time before the newest sample:
// at least the 5 minutes the sample ring holds at 10 Hz and the longest window the control API
// serves (control.MaxHistoryWindow). Older fault events are not lost: they are folded into a base
// that says which faults were active at the cutoff (see Broker.HistoryWithFaults).
const FaultRetention = 300 * time.Second

// FaultHistoryMax is the safety valve of the fault history: the most fault events the broker keeps
// within FaultRetention, more than 100 per second of sim time for the whole retention. When the
// retained events plus the ones a change would add exceed it, FaultRoom says no and the engine
// refuses the fault set or update (fault_history_full) instead of dropping history. Clears never ask,
// so the retained events stay within FaultHistoryMax plus the clears of the faults still active.
const FaultHistoryMax = 1 << 15

// Sample is one port's entry of a sample event. Duty and RPM are null (nil) while the firmware is
// not on the sim-bus: a gap in the plot, never a made-up zero.
//
// Tach is the port's tach reading (the last completed 1 s gate, see the tach event): null while the
// firmware is not on the bus and while the port has no reading yet.
type Sample struct {
	Port int      `json:"port"`
	Duty *float64 `json:"duty"`
	RPM  *float64 `json:"rpm"`
	Tach *float64 `json:"tach"`
}

// Load is the V of a load event: the airflow and electrical power of a port derived from its fan's
// datasheet values by the fan laws on the shaft rpm. Both keys are always present; a fan without
// datasheet values has null for both, never 0 (D-16).
type Load struct {
	AirflowM3h *float64 `json:"airflow_m3h"`
	PowerW     *float64 `json:"power_w"`
}

// Event is one change. T is simulator time in microseconds, Seq a strictly increasing number per
// broker. V holds the new value; its meaning depends on K (see the Kinds list in the SUMMARY of
// plan 02-06): duty and rpm a number, state running|stopped, fan an id, button a bool, env a
// number, firmware a bool, sim "restarted", "behind" or "in_sync", sample a []Sample with one entry
// per port. tach: V is the rpm of the last completed 1 s gate of the port, or null (a nil *float64,
// encoded as "v":null) while it has none; it changes at most once per sim second.
// load: V is a Load, emitted on a change of either value (or of null-ness) in the once-per-second rpm
// sample and right after a fan swap.
// fault: one change of a port's fault set. ID is the fault kind, Group its conflict group (mech, tach
// or plug), Action set, update or clear, and V the params object of the fault ({} for a kind without
// parameters; for a clear the params it had). Reason says why a change was not asked for by a client:
// replaced (a fault of the same group took its place), fan_swap or engine_stopped (arrive with plan
// 05-04). Fault events are retained by time, not by count: the broker keeps every one within
// FaultRetention of sim time and folds older ones into a base, so a history served for any window
// the API accepts is exact. That rests on fault events arriving with a t that never decreases with
// seq (the engine emits them in order) and on the fold cutoff never decreasing.
type Event struct {
	T       int64    `json:"t"`
	K       string   `json:"k"`
	Seq     uint64   `json:"seq"`
	Port    int      `json:"port,omitempty"`
	ID      string   `json:"id,omitempty"`
	V       any      `json:"v,omitempty"`
	Strip   []string `json:"strip,omitempty"`
	Dropped uint64   `json:"dropped,omitempty"`
	// Group and Action describe a fault event: the conflict group of its kind and what happened to it
	// (set, update or clear).
	Group  string `json:"group,omitempty"`
	Action string `json:"action,omitempty"`
	// Reason says why a button event happened when it was not a client's request: "max_hold" for a
	// release by the engine after the button's max hold (D-15), "engine_stopped" for a release by
	// an engine that stopped (simulator restart, `sil down` or an engine failure) while the button
	// was held. On a fault event it is replaced | fan_swap | engine_stopped.
	Reason string `json:"reason,omitempty"`
	// Gap marks the first sample of an engine: sim time ran on while the simulator was away, so a
	// plot must break the line before it. Clients draw the marker, they never infer it from timing.
	Gap bool `json:"gap,omitempty"`
}

// Errors of Subscribe.
var (
	ErrTooMany = errors.New("too many event streams")
	ErrClosed  = errors.New("the event broker is closed")
)

// UnknownKind returns the first of kinds that is not in Kinds (or SampleKind), or "".
func UnknownKind(kinds []string) string {
	for _, k := range kinds {
		known := k == SampleKind
		for _, want := range Kinds {
			if k == want {
				known = true
				break
			}
		}
		if !known {
			return k
		}
	}
	return ""
}

// Broker fans events out to subscribers. All methods are safe for concurrent use.
type Broker struct {
	buf int

	mu     sync.Mutex
	seq    uint64
	subs   map[*Sub]struct{}
	closed bool

	// ring holds the last HistoryCap sample events: ringN of them, the oldest at ringStart. It is
	// filled in Publish under mu, in the same critical section that assigns seq, so a History call
	// sees exactly the samples up to the seq it returns.
	ring      [HistoryCap]Event
	ringStart int
	ringN     int

	// faults holds the retained fault events in seq order, used as a queue: events are appended at
	// the back and folded away from the front (faultHead), so memory follows the number of retained
	// events. faultBase holds, per (port, kind), the latest set or update of a fault that was active
	// when the events before the cutoff were folded (a clear deletes the entry). Events are folded
	// only when their t is below min(oldest sample t, newest sample t - FaultRetention), never by
	// count. faultMax is FaultHistoryMax (a field so a test can use a small cap). Filled in Publish
	// under mu, in the same critical section that assigns seq, like the sample ring.
	faults    []Event
	faultHead int
	faultBase map[faultKey]Event
	faultMax  int
}

// faultKey identifies a fault of a port: one fault per kind can be active on a port.
type faultKey struct {
	port int
	id   string
}

// NewBroker returns an empty broker whose subscribers buffer SubscriberBuffer events.
func NewBroker() *Broker { return newBroker(SubscriberBuffer) }

func newBroker(buf int) *Broker {
	return &Broker{buf: buf, subs: map[*Sub]struct{}{}, faultBase: map[faultKey]Event{}, faultMax: FaultHistoryMax}
}

// Sub is one subscription. Read events from C; call Close when done.
type Sub struct {
	b     *Broker
	ch    chan Event
	kinds map[string]bool // nil = every kind
	start uint64

	// Guarded by b.mu.
	dropped     uint64 // events lost since the last delivered one
	lastDropSeq uint64
	lastDropT   int64
	closed      bool
}

// Publish stamps ev with the next seq and offers it to every subscriber whose filter accepts it.
// It never blocks: a subscriber whose queue is full loses the event and is told with a lagged
// event before its next delivered one. After Close it does nothing.
func (b *Broker) Publish(ev Event) uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return b.seq
	}
	b.seq++
	ev.Seq = b.seq
	switch ev.K {
	case SampleKind:
		b.record(ev)
		b.evictFaults()
	case FaultEventKind:
		b.recordFault(ev)
	}
	for s := range b.subs {
		s.offer(ev)
	}
	return ev.Seq
}

// record appends the sample ev to the ring, dropping the oldest one when it is full. The broker's
// lock is held.
func (b *Broker) record(ev Event) {
	if b.ringN < HistoryCap {
		b.ring[(b.ringStart+b.ringN)%HistoryCap] = ev
		b.ringN++
		return
	}
	b.ring[b.ringStart] = ev
	b.ringStart = (b.ringStart + 1) % HistoryCap
}

// recordFault appends the fault event ev to the retained events and folds the ones that left the
// retention. The broker's lock is held.
func (b *Broker) recordFault(ev Event) {
	b.faults = append(b.faults, ev)
	b.evictFaults()
}

// evictFaults folds the front fault events whose t is below the cutoff, min(oldest sample t, newest
// sample t - FaultRetention), into faultBase. It never folds or drops by count, and does nothing
// while there is no sample (the cutoff needs one). The cutoff never decreases, and fault events
// arrive with a t that never decreases with seq, so the folded events are exactly the ones before
// the cutoff. The broker's lock is held.
func (b *Broker) evictFaults() {
	if b.ringN == 0 {
		return
	}
	cutoff := b.ring[b.ringStart].T
	if c := b.ring[(b.ringStart+b.ringN-1)%HistoryCap].T - FaultRetention.Microseconds(); c < cutoff {
		cutoff = c
	}
	for b.faultHead < len(b.faults) && b.faults[b.faultHead].T < cutoff {
		foldFault(b.faultBase, b.faults[b.faultHead])
		b.faults[b.faultHead] = Event{} // release the params map
		b.faultHead++
	}
	if b.faultHead > 0 && b.faultHead >= len(b.faults)/2 {
		n := copy(b.faults, b.faults[b.faultHead:])
		clear(b.faults[n:])
		b.faults = b.faults[:n]
		b.faultHead = 0
	}
}

// foldFault applies one fault event to a set of active faults: a set or update stores it under its
// (port, kind), a clear deletes the entry.
func foldFault(m map[faultKey]Event, ev Event) {
	k := faultKey{ev.Port, ev.ID}
	if ev.Action == "clear" {
		delete(m, k)
		return
	}
	m[k] = ev
}

// FaultRoom reports whether the retained fault events can take n more: it is the valve the engine
// asks before a fault set or update (a change that adds n events). Clears never ask, so the retained
// events stay within FaultHistoryMax plus the clears of the faults still active.
func (b *Broker) FaultRoom(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.faults)-b.faultHead+n <= b.faultMax
}

// History returns the sample events of the ring whose t is within window of the newest one, oldest
// first (seq order), together with the broker seq they are consistent with: every sample up to
// that seq is in the result or older than the window. A window of 0 or less returns the whole
// ring. The result is a copy and never nil.
func (b *Broker) History(window time.Duration) (seq uint64, samples []Event) {
	seq, samples, _, _, _ = b.HistoryWithFaults(window)
	return seq, samples
}

// HistoryWithFaults is History plus the fault history of the same window, all consistent with the
// returned seq (D-19): faults holds every fault event with t at or after from, in seq order;
// atStart holds, for each fault active at from, its latest set or update event, sorted by seq; from
// is the window start in microseconds of sim time, the newest sample's t minus window (the oldest
// sample's t for a window of 0 or less, 0 while there is no sample). A window above FaultRetention
// is served as FaultRetention, for the samples and the faults alike.
//
// Both lists are exact for every window start this method can produce: only events before the fold
// cutoff were folded away, and the cutoff never exceeds a window start. The slices are copies and
// never nil.
func (b *Broker) HistoryWithFaults(window time.Duration) (seq uint64, samples, faults, atStart []Event, from int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if window > FaultRetention {
		window = FaultRetention
	}
	samples, faults, atStart = []Event{}, []Event{}, []Event{}
	if b.ringN == 0 {
		return b.seq, samples, faults, atStart, 0
	}
	newest := b.ring[(b.ringStart+b.ringN-1)%HistoryCap].T
	if window > 0 {
		from = newest - window.Microseconds()
	} else {
		from = b.ring[b.ringStart].T
	}
	for i := 0; i < b.ringN; i++ {
		ev := b.ring[(b.ringStart+i)%HistoryCap]
		if window > 0 && ev.T < from {
			continue
		}
		samples = append(samples, ev)
	}
	active := make(map[faultKey]Event, len(b.faultBase))
	for k, ev := range b.faultBase {
		active[k] = ev
	}
	for _, ev := range b.faults[b.faultHead:] {
		if ev.T >= from {
			faults = append(faults, ev)
			continue
		}
		foldFault(active, ev)
	}
	for _, ev := range active {
		atStart = append(atStart, ev)
	}
	sort.Slice(atStart, func(i, j int) bool { return atStart[i].Seq < atStart[j].Seq })
	return b.seq, samples, faults, atStart, from
}

// offer queues ev for s. The broker's lock is held. A subscription without kinds gets every kind
// of Kinds but not the opt-in samples.
func (s *Sub) offer(ev Event) {
	if s.kinds == nil && ev.K == SampleKind {
		return
	}
	if s.kinds != nil && !s.kinds[ev.K] {
		return
	}
	need := 1
	if s.dropped > 0 {
		need = 2 // the lagged marker and the event
	}
	if cap(s.ch)-len(s.ch) < need {
		s.dropped++
		s.lastDropSeq, s.lastDropT = ev.Seq, ev.T
		return
	}
	if s.dropped > 0 {
		s.ch <- Event{T: s.lastDropT, K: "lagged", Seq: s.lastDropSeq, Dropped: s.dropped}
		s.dropped = 0
	}
	s.ch <- ev
}

// Seq is the seq of the last published event (0 before the first).
func (b *Broker) Seq() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seq
}

// Subscribe registers a subscriber for kinds (empty = all). It fails with ErrTooMany at
// MaxSubscribers, ErrClosed after Close and with an error for a kind that is not in Kinds.
func (b *Broker) Subscribe(kinds []string) (*Sub, error) {
	if k := UnknownKind(kinds); k != "" {
		return nil, errors.New("unknown event kind " + k)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, ErrClosed
	}
	if len(b.subs) >= MaxSubscribers {
		return nil, ErrTooMany
	}
	s := &Sub{b: b, ch: make(chan Event, b.buf), start: b.seq}
	if len(kinds) > 0 {
		s.kinds = make(map[string]bool, len(kinds))
		for _, k := range kinds {
			s.kinds[k] = true
		}
	}
	b.subs[s] = struct{}{}
	return s, nil
}

// Close ends every subscription (their channels close after the buffered events) and makes later
// Subscribe calls fail. Idempotent.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for s := range b.subs {
		s.closed = true
		close(s.ch)
	}
	b.subs = map[*Sub]struct{}{}
}

// C delivers the subscriber's events; it is closed by Broker.Close or Sub.Close.
func (s *Sub) C() <-chan Event { return s.ch }

// Start is the broker seq at the moment of subscription: every event with a higher seq that
// passes the filter reaches C (or is counted by a lagged event).
func (s *Sub) Start() uint64 { return s.start }

// Close ends this subscription and frees its slot. Idempotent.
func (s *Sub) Close() {
	s.b.mu.Lock()
	defer s.b.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	delete(s.b.subs, s)
	close(s.ch)
}
