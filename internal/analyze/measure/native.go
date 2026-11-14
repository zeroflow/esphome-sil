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
}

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
	lastT   int64 // stamp of the last record of any tag
	stats   BoardStats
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
	if err := m.Send(ctx, line); err != nil {
		return nil, err
	}
	actx, cancel := clock.WithTimeout(ctx, m.clk, o.AckTimeout)
	defer cancel()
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

// absorb files one item of the board.
func (b *NativeBoard) absorb(it Item) error {
	switch it.Kind {
	case ItemSamples:
		for _, r := range it.Records {
			b.haveRec, b.lastT = true, r.T
			if r.Seg >= 0 {
				b.recs = append(b.recs, r)
				b.stats.Records++
			}
		}
	case ItemEvent:
		ev := it.Event
		switch ev.Kind {
		case "cfg":
			b.cfg = &ev
		case "go":
			b.gos[ev.Seg] = ev
		case "end":
			b.ends[ev.Seg] = ev
		}
	}
	return nil
}

// complete reports whether the board has passed the end of seg's dwell and, when it has, hands out seg's
// Effect and samples. seg is over when the board has switched to next (the go event of next) or, for the last
// segment, has ended the plan (the end event), and a sample record stamped at or after that time has arrived:
// records leave the board in stamp order, so that record proves every sample of seg has been seen.
func (b *NativeBoard) complete(seg SegmentSpec, next *SegmentSpec) (Effect, []recording.Sample, bool, error) {
	g, ok := b.gos[seg.Index]
	if !ok {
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
	var out []recording.Sample
	keep := b.recs[:0]
	for _, r := range b.recs {
		switch {
		case r.Seg == seg.Index:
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
