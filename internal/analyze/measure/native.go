package measure

import (
	"context"
	"fmt"
	"time"

	"github.com/zeroflow/esphome-sil/internal/analyze/meterline"
	"github.com/zeroflow/esphome-sil/internal/analyze/recording"
	"github.com/zeroflow/esphome-sil/internal/clock"
)

// NativeOptions describes the run a NativeBoard is built for.
type NativeOptions struct {
	// Port is the fan port (1..4) the plan drives; it goes into the recording header.
	Port int
	// Board is the fixed board id of the recording header (never the device name), Date the UTC day of the
	// run (YYYY-MM-DD).
	Board, Date string
	// SampleMS and Batch are the sample period and the records per publish asked of the board (the C command).
	SampleMS, Batch int
	// AckTimeout bounds the wait for the board's answer to the C command; default 3 s.
	AckTimeout time.Duration
	// AbortBudget bounds Abort: the time, on the meter's clock, the board has to acknowledge the stop command;
	// default 2 s (the S4 limit for X).
	AbortBudget time.Duration
}

// DefaultAbortBudget is the time Abort waits for the board's fs abort event (D-18).
const DefaultAbortBudget = 2 * time.Second

// StockReading is one reading of a stock fan speed sensor, the cross-check channel. The stock sensor
// publishes without a device stamp, so AfterT is the device time of the last sample record seen before the
// reading arrived (0 when none), the closest placement on device time there is.
type StockReading struct {
	Port   int
	RPM    float32
	AfterT int64
}

// BoardStats is what a run saw beyond the recording: Holes is the number of sequence numbers missing between
// the recorded samples (the lost batches; the recording keeps them as gaps and never fills them), OtherPulses
// the count increase of each port during the run (the index of the measured port stays 0: it is the
// recording), Records the sample records recorded, Stock the stock readings.
type BoardStats struct {
	Holes       int
	OtherPulses [4]int64
	Records     int
	Stock       []StockReading
	// Reset says why the run saw the board restart (device time, sequence number or a count going back);
	// empty when it did not. A restart ends the run as board_unreachable, so a recording that is read back
	// never carries one: CheckGaps checks it all the same (rule reset).
	Reset string
}

// NativeBoard is a Board backed by a board running the measuring firmware (analyze/firmware): the plan runs
// on the device on device time, the host only queues the segments one ahead of the one it waits for (D-13)
// and files what comes back by the device's own stamps and tags, never by arrival (D-14).
type NativeBoard struct {
	m    *Meter
	o    NativeOptions
	info BoardInfo
	cfg  *meterline.Event

	queued int // highest plan segment index sent to the board, -1 before the first
	cur    int // the plan segment of the Segment call in progress, -1 before the first

	gos  map[int]meterline.Event // go events by plan segment
	ends map[int]meterline.Event // end events by plan segment
	recs []meterline.Record      // recorded-tag records not yet handed out, in stamp order

	haveRec bool
	lastT   int64    // stamp of the last record of any tag
	lastSeq uint32   // its seq
	lastN   [4]int64 // its counts

	haveKept bool // a record of the run was kept
	keptSeq  uint32
	firstN   [4]int64 // the counts of the first kept record
	stats    BoardStats
}

// NewNativeBoard configures the board for the run (the C command: sample period and batch), waits for it to
// acknowledge, and returns a board whose Info carries what the board answered. It takes over m: m.Next is
// the board's from here on.
func NewNativeBoard(ctx context.Context, m *Meter, o NativeOptions) (*NativeBoard, error) {
	if o.Port < 1 || o.Port > meterline.Ports {
		return nil, fmt.Errorf("port %d is outside 1..%d", o.Port, meterline.Ports)
	}
	if o.AckTimeout <= 0 {
		o.AckTimeout = 3 * time.Second
	}
	line, err := meterline.FormatC(o.SampleMS, o.Batch)
	if err != nil {
		return nil, err
	}
	b := &NativeBoard{m: m, o: o, queued: -1, cur: -1, gos: map[int]meterline.Event{}, ends: map[int]meterline.Event{}}
	actx, cancel := clock.WithTimeout(ctx, m.clk, o.AckTimeout)
	defer cancel()
	// When a client subscribes the board replays the last sample line and the last event it published, which
	// may be those of an earlier client's session (the hold of a refused preflight, the last segments of a
	// plan that was cut short). They are not this session's data. The board answers the requests of a client in
	// order, so everything that arrives before the info text it publishes for an I command is the replay or
	// idle sampling: it is read and dropped before the first command of the run.
	if err := m.Send(ctx, meterline.FormatI()); err != nil {
		return nil, err
	}
	for drained := false; !drained; {
		it, err := m.Next(actx)
		if err != nil {
			if ctx.Err() == nil && clock.TimedOut(actx) {
				return nil, m.errf(CodeMeasurementInvalid, nil, "the board did not answer the info request within %s", o.AckTimeout)
			}
			return nil, err
		}
		drained = it.Kind == ItemInfo
	}
	if err := m.Send(ctx, line); err != nil {
		return nil, err
	}
	for b.cfg == nil {
		it, err := m.Next(actx)
		if err != nil {
			if ctx.Err() == nil && clock.TimedOut(actx) {
				return nil, m.errf(CodeMeasurementInvalid, nil, "the board did not answer the configuration command within %s", o.AckTimeout)
			}
			return nil, err
		}
		if err := b.absorb(it); err != nil {
			return nil, err
		}
	}
	if b.cfg.SampleMS != o.SampleMS || b.cfg.Batch != o.Batch {
		return nil, m.errf(CodeMeasurementInvalid, nil, "the board configured %d ms x %d instead of %d ms x %d",
			b.cfg.SampleMS, b.cfg.Batch, o.SampleMS, o.Batch)
	}
	esphome := m.DeviceInfo().ESPHomeVersion
	if esphome == "" {
		esphome = "unknown"
	}
	b.info = BoardInfo{Board: o.Board, Port: o.Port, SamplePeriod: time.Duration(b.cfg.SampleMS) * time.Millisecond,
		Date: o.Date, ESPHome: esphome}
	return b, nil
}

// Info describes the board for the recording header: the fixed board id and port of the options, the
// sample period the board confirmed, the ESPHome version it reported, no seed.
func (b *NativeBoard) Info() BoardInfo { return b.info }

// Stats is what the run saw beyond the recording.
func (b *NativeBoard) Stats() BoardStats { return b.stats }

// Abort commands 100 % on every port (the X command) and waits for the board to acknowledge it with its fs
// abort event, so a run that ends for any reason leaves the fans at full speed before the client goes (D-18).
// It runs on a context of its own with the AbortBudget on the meter's clock, because the context of the run is
// usually the reason for the abort and cannot carry it. It returns nil on the acknowledgement; otherwise an
// error saying why there was none, in which case the board's disconnect fail-safe is what applies. reason
// says why the run is aborting and appears in the error. Abort is safe to call on a board that is idle or
// whose plan has already ended; it reads and drops what the board sends until the acknowledgement.
func (b *NativeBoard) Abort(reason string) error {
	budget := b.o.AbortBudget
	if budget <= 0 {
		budget = DefaultAbortBudget
	}
	ctx, cancel := clock.WithTimeout(context.Background(), b.m.clk, budget)
	defer cancel()
	b.m.resetStale() // a silent board gets the whole budget to answer, not a stale error at once
	if err := b.m.Send(ctx, meterline.FormatX()); err != nil {
		return fmt.Errorf("abort (%s): the stop command could not be sent: %w", reason, err)
	}
	for {
		it, err := b.m.Next(ctx)
		if err != nil {
			if clock.TimedOut(ctx) {
				return fmt.Errorf("abort (%s): the board did not acknowledge within %s", reason, budget)
			}
			return fmt.Errorf("abort (%s): %w", reason, err)
		}
		if it.Kind != ItemEvent || it.Event.Kind != "fs" {
			continue
		}
		switch it.Event.Reason {
		case "abort":
			return nil
		case "boot":
			return fmt.Errorf("abort (%s): the board restarted, which is 100 %% as well", reason)
		}
	}
}

// Close tells the board the client is leaving (the DisconnectRequest); the board then runs its own fail-safe.
// Abort goes first.
func (b *NativeBoard) Close() error { return b.m.Close() }

// Current is the plan segment of the Segment call in progress or last made, -1 before the first.
func (b *NativeBoard) Current() int { return b.cur }

// Segment queues seg (and, when it is not yet on the board, next: one segment of lookahead, so the board
// switches duty on its own clock), then returns once the board has passed the end of seg's dwell. The Effect
// is the device time of seg's go event and the level it applied; the samples are the records tagged with seg.
func (b *NativeBoard) Segment(ctx context.Context, seg SegmentSpec, next *SegmentSpec) (Effect, []recording.Sample, error) {
	b.cur = seg.Index
	if seg.Index > b.queued {
		if err := b.queue(ctx, seg); err != nil {
			return Effect{}, nil, err
		}
	}
	if next != nil && next.Index > b.queued {
		if err := b.queue(ctx, *next); err != nil {
			return Effect{}, nil, err
		}
	}
	for {
		eff, out, done, err := b.complete(seg, next)
		if err != nil {
			return Effect{}, nil, err
		}
		if done {
			return eff, out, nil
		}
		it, err := b.m.Next(ctx)
		if err != nil {
			return Effect{}, nil, err
		}
		if err := b.absorb(it); err != nil {
			return Effect{}, nil, err
		}
	}
}

// queue sends the Q command of one plan segment.
func (b *NativeBoard) queue(ctx context.Context, seg SegmentSpec) error {
	line, err := meterline.FormatQ(seg.Index, b.o.Port, seg.Duty, int(seg.Dwell/time.Millisecond))
	if err != nil {
		return b.m.errf(CodeMeasurementInvalid, map[string]any{"segment": seg.Index}, "segment %d cannot be sent to the board: %v", seg.Index, err)
	}
	if err := b.m.Send(ctx, line); err != nil {
		return err
	}
	b.queued = seg.Index
	return nil
}

// maxStockReadings bounds the stock readings kept (a plan lasts at most 2 h, one reading a second per port).
const maxStockReadings = 4 * 7200 * 2

// invalid is the measurement_invalid error of plan segment seg (-1: none in particular).
func (b *NativeBoard) invalid(seg int, format string, a ...any) error {
	var detail map[string]any
	if seg >= 0 {
		detail = map[string]any{"segment": seg}
	}
	return b.m.errf(CodeMeasurementInvalid, detail, format, a...)
}

// restarted is the board_unreachable error of a device that began again.
func (b *NativeBoard) restarted(why string) error {
	if b.stats.Reset == "" {
		b.stats.Reset = why
	}
	return b.m.errf(CodeBoardUnreachable, map[string]any{"reason": "restarted"}, "the board restarted (%s)", why)
}

// absorb files one item of the board.
func (b *NativeBoard) absorb(it Item) error {
	switch it.Kind {
	case ItemSamples:
		for _, r := range it.Records {
			if b.haveRec && (r.T <= b.lastT || r.Seq <= b.lastSeq) {
				return b.restarted("device time or sequence number went back")
			}
			if b.haveRec {
				for i := range r.N {
					if r.N[i] < b.lastN[i] {
						return b.restarted(fmt.Sprintf("the count of port %d went back", i+1))
					}
				}
			}
			b.haveRec, b.lastT, b.lastSeq, b.lastN = true, r.T, r.Seq, r.N
			if r.Seg < 0 {
				continue // the sampler runs while the board is idle; those records are not the run's
			}
			if b.haveKept {
				// A hole in the seq is a lost batch: kept as a hole, never filled or asked for again (D-15).
				b.stats.Holes += int(r.Seq - b.keptSeq - 1)
			} else {
				b.firstN = r.N
			}
			b.haveKept, b.keptSeq = true, r.Seq
			for i := range r.N {
				if i != b.o.Port-1 {
					b.stats.OtherPulses[i] = r.N[i] - b.firstN[i]
				}
			}
			b.recs = append(b.recs, r)
			b.stats.Records++
		}
	case ItemStock:
		if len(b.stats.Stock) < maxStockReadings {
			b.stats.Stock = append(b.stats.Stock, StockReading{Port: it.Port, RPM: it.RPM, AfterT: b.lastT})
		}
	case ItemEvent:
		return b.absorbEvent(it.Event)
	}
	return nil
}

func (b *NativeBoard) absorbEvent(ev meterline.Event) error {
	switch ev.Kind {
	case "cfg":
		b.cfg = &ev
	case "go":
		if _, dup := b.gos[ev.Seg]; dup {
			return b.invalid(ev.Seg, "the board started segment %d twice", ev.Seg)
		}
		if ev.Port != b.o.Port {
			return b.invalid(ev.Seg, "the board started segment %d on port %d, not on port %d", ev.Seg, ev.Port, b.o.Port)
		}
		if max := b.m.Info().MaxDuty; ev.Max != max {
			return b.invalid(ev.Seg, "the board started segment %d with full scale %d, its info says %d", ev.Seg, ev.Max, max)
		}
		b.gos[ev.Seg] = ev
	case "end":
		b.ends[ev.Seg] = ev
	case "fs":
		if ev.Reason == "boot" {
			return b.restarted("it ran its boot fail-safe")
		}
		if b.queued >= 0 {
			return b.invalid(b.cur, "the board ran its fail-safe (%s) and stopped the plan", ev.Reason)
		}
	case "err":
		if b.cfg == nil && ev.Code == "busy" {
			return b.invalid(-1, "the board is running a plan; it falls back to 100 %% on its own when the old client is gone")
		}
		return b.invalid(b.cur, "the board refused a command: %s", ev.Code)
	}
	return nil
}

// complete reports whether the board has passed the end of seg's dwell and, when it has, hands out seg's
// Effect and samples. seg is over when the board has switched to next (the go event of next) or, for the last
// segment, has ended the plan (the end event), and a sample record stamped at or after that time has arrived:
// records leave the board in stamp order, so that record proves every sample of seg has been seen.
func (b *NativeBoard) complete(seg SegmentSpec, next *SegmentSpec) (Effect, []recording.Sample, bool, error) {
	if e, ended := b.ends[seg.Index]; ended && next != nil {
		return Effect{}, nil, false, b.invalid(seg.Index,
			"the device stopped the plan at segment %d: it ended its queue at %d us, so the next segment did not reach it in time or was never queued", seg.Index, e.T)
	}
	g, ok := b.gos[seg.Index]
	if !ok {
		for k := range b.gos {
			if k > seg.Index {
				return Effect{}, nil, false, b.invalid(seg.Index, "the board never acknowledged segment %d (no go event before segment %d)", seg.Index, k)
			}
		}
		for _, r := range b.recs {
			if r.Seg >= seg.Index {
				return Effect{}, nil, false, b.invalid(seg.Index, "the board never acknowledged segment %d (a record of it came without a go event)", seg.Index)
			}
		}
		return Effect{}, nil, false, nil
	}
	var tEnd int64
	if next != nil {
		g2, ok := b.gos[next.Index]
		if !ok {
			return Effect{}, nil, false, nil
		}
		tEnd = g2.T
	} else {
		e, ok := b.ends[seg.Index]
		if !ok {
			return Effect{}, nil, false, nil
		}
		tEnd = e.T
	}
	if !b.haveRec || b.lastT < tEnd {
		return Effect{}, nil, false, nil
	}
	eff := Effect{T: time.Duration(g.T) * time.Microsecond, Applied: meterline.Applied(g.K, g.Max)}
	if d := eff.Applied - seg.Duty; d > 1/float64(g.Max) || d < -1/float64(g.Max) {
		return Effect{}, nil, false, b.invalid(seg.Index, "the board applied duty %g for segment %d, which asked for %g", eff.Applied, seg.Index, seg.Duty)
	}
	var out []recording.Sample
	keep := b.recs[:0]
	for _, r := range b.recs {
		switch {
		case r.Seg == seg.Index:
			if r.K != g.K {
				return Effect{}, nil, false, b.invalid(seg.Index,
					"a sample record of segment %d carries level %d, its go event %d: the board did not hold the duty it acknowledged", seg.Index, r.K, g.K)
			}
			if r.T < g.T || r.T > tEnd {
				return Effect{}, nil, false, b.invalid(seg.Index, "a sample record of segment %d is stamped %d us, outside the segment (%d to %d us)", seg.Index, r.T, g.T, tEnd)
			}
			out = append(out, recording.Sample{Seq: int64(r.Seq), T: r.T, N: r.N[b.o.Port-1]})
		case r.Seg > seg.Index:
			keep = append(keep, r)
		}
	}
	b.recs = keep
	delete(b.gos, seg.Index)
	delete(b.ends, seg.Index)
	return eff, out, true, nil
}
